package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestImportDoesNotParse(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	counter := &countingAnalyzer{}
	project, err := store.Import(context.Background(), executable, WithAnalyzer(counter))
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	defer project.Close()

	if counter.Calls() != 0 {
		t.Fatalf("import parsed %d time(s)", counter.Calls())
	}
	binary := project.Binary()
	if binary.SectionCount == 0 || binary.SymbolCount == 0 || binary.FunctionCount == 0 {
		t.Fatalf("base metadata is incomplete: %+v", binary)
	}
	stats, err := project.Stats(context.Background())
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.AssemblyArtifacts != 0 || stats.LowIRArtifacts != 0 {
		t.Fatalf("import stored derived rows: %+v", stats)
	}

	ctx := context.Background()
	if _, err := project.Symbols(ctx, SymbolQuery{Limit: 10}); err != nil {
		t.Fatalf("symbols: %v", err)
	}
	if _, err := project.Functions(ctx, FunctionQuery{Limit: 10}); err != nil {
		t.Fatalf("functions: %v", err)
	}
	function := pickTestFunction(t, project, "TestImportDoesNotParse")
	if _, err := project.ResolveFunction(ctx, function.Name); err != nil {
		t.Fatalf("resolve function: %v", err)
	}
	if _, err := project.AddressMap(ctx, function.Address); err != nil {
		t.Fatalf("address map: %v", err)
	}
	if counter.Calls() != 0 {
		t.Fatalf("base queries parsed %d time(s)", counter.Calls())
	}
}

func TestSymbolQueriesDoNotParse(t *testing.T) {
	counter := &countingAnalyzer{}
	project := newTestProject(t, WithAnalyzer(counter))
	ctx := context.Background()

	symbols, err := project.Symbols(ctx, SymbolQuery{Kind: "function", Limit: 5})
	if err != nil {
		t.Fatalf("symbols: %v", err)
	}
	if len(symbols.Items) == 0 {
		t.Skip("test binary has no function symbols")
	}
	if _, err := project.ResolveSymbol(ctx, symbols.Items[0].Name); err != nil {
		t.Fatalf("resolve symbol: %v", err)
	}
	if _, err := project.Sections(ctx); err != nil {
		t.Fatalf("sections: %v", err)
	}
	if counter.Calls() != 0 {
		t.Fatalf("symbol queries parsed %d time(s)", counter.Calls())
	}
}

func TestPaginationWalksEveryRowOnce(t *testing.T) {
	counter := &countingAnalyzer{}
	project := newTestProject(t, WithAnalyzer(counter))
	ctx := context.Background()

	seen := make(map[int64]bool)
	cursor := ""
	pages := 0
	for {
		page, err := project.Symbols(ctx, SymbolQuery{Limit: 250, Cursor: cursor})
		if err != nil {
			t.Fatalf("symbols page: %v", err)
		}
		if len(page.Items) > 250 {
			t.Fatalf("page returned %d rows for limit 250", len(page.Items))
		}
		for _, symbol := range page.Items {
			if seen[symbol.ID] {
				t.Fatalf("symbol %d appeared twice", symbol.ID)
			}
			seen[symbol.ID] = true
		}
		pages++
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
		if pages > 10000 {
			t.Fatal("pagination did not terminate")
		}
	}
	stats, err := project.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if int64(len(seen)) != stats.Symbols {
		t.Fatalf("walked %d symbols, database has %d", len(seen), stats.Symbols)
	}
	if counter.Calls() != 0 {
		t.Fatalf("pagination parsed %d time(s)", counter.Calls())
	}
}

func TestResolveAndAddressForms(t *testing.T) {
	project := newTestProject(t)
	ctx := context.Background()
	function := pickTestFunction(t, project, "TestResolveAndAddressForms")

	byHex, err := project.ResolveFunction(ctx, fmt.Sprintf("0x%x", function.Address))
	if err != nil {
		t.Fatalf("resolve hex: %v", err)
	}
	byDecimal, err := project.ResolveFunction(ctx, fmt.Sprintf("%d", function.Address))
	if err != nil {
		t.Fatalf("resolve decimal: %v", err)
	}
	if byHex.ID != function.ID || byDecimal.ID != function.ID {
		t.Fatalf("address forms resolved different functions: %d / %d / %d", function.ID, byHex.ID, byDecimal.ID)
	}
	inside := function.Address + function.Size/2
	containing, err := project.ResolveFunction(ctx, fmt.Sprintf("0x%x", inside))
	if err != nil {
		t.Fatalf("resolve inside: %v", err)
	}
	if containing.ID != function.ID {
		t.Fatalf("inside address resolved function %d, want %d", containing.ID, function.ID)
	}
	if _, err := project.ResolveFunction(ctx, "definitely-not-a-symbol-xyz"); !errors.Is(err, ErrNoFunction) {
		t.Fatalf("unknown function error = %v, want ErrNoFunction", err)
	}
}

func TestSchemaVersionRejected(t *testing.T) {
	dir, id := copyFixtureDatabase(t)
	path := filepath.Join(dir, id+".sqlite")
	project := openFixtureProject(t, dir, id)
	if err := project.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	writer, err := openWriter(path, false)
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	if _, err := writer.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatalf("bump version: %v", err)
	}
	writer.Close()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	if _, err := store.OpenID(context.Background(), id); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("open with newer schema: %v, want ErrUnsupportedSchema", err)
	}
}

func TestStoreListAndIdempotentImport(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	ctx := context.Background()
	first, err := store.Import(ctx, executable)
	if err != nil {
		t.Fatalf("first import: %v", err)
	}
	firstStats, err := first.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	second, err := store.Import(ctx, executable)
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	defer second.Close()
	secondStats, err := second.Stats(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if firstStats.Symbols != secondStats.Symbols || firstStats.Functions != secondStats.Functions {
		t.Fatalf("reimport changed row counts: %d/%d -> %d/%d",
			firstStats.Symbols, firstStats.Functions, secondStats.Symbols, secondStats.Functions)
	}
	summaries, err := store.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(summaries) != 1 || summaries[0].ProjectID != second.ID() {
		t.Fatalf("store list = %+v", summaries)
	}
}

func TestSymbolsAndFunctionsFiltering(t *testing.T) {
	project := newTestProject(t)
	ctx := context.Background()
	functions, err := project.Functions(ctx, FunctionQuery{NameContains: "Test", Limit: 1000})
	if err != nil {
		t.Fatalf("functions: %v", err)
	}
	if len(functions.Items) == 0 {
		t.Fatal("no functions matched")
	}
	addresses := make([]uint64, 0, len(functions.Items))
	for _, function := range functions.Items {
		addresses = append(addresses, function.Address)
	}
	if !sort.SliceIsSorted(addresses, func(i, j int) bool { return addresses[i] < addresses[j] }) {
		t.Fatal("function list is not in address order")
	}
	imported := true
	symbols, err := project.Symbols(ctx, SymbolQuery{Imported: &imported, Limit: 10})
	if err != nil {
		t.Fatalf("imported symbols: %v", err)
	}
	for _, symbol := range symbols.Items {
		if !symbol.Imported {
			t.Fatalf("imported filter returned %+v", symbol)
		}
	}
}

func TestImportLeavesNoStagingDatabase(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	project, err := store.Import(context.Background(), executable)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	dbPath := project.DatabasePath()
	if err := project.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("published database missing: %v", err)
	}
	matches, err := filepath.Glob(dbPath + ".building.*")
	if err != nil {
		t.Fatalf("glob staging: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("staging files left behind: %v", matches)
	}
	reopened, err := store.OpenID(context.Background(), project.ID())
	if err != nil {
		t.Fatalf("reopen published database: %v", err)
	}
	_ = reopened.Close()
}

func TestWithSyncFullUsesFullSynchronous(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sync.sqlite")
	db, err := createDatabase(path, true)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer db.Close()
	var mode int
	if err := db.QueryRow(`PRAGMA synchronous`).Scan(&mode); err != nil {
		t.Fatalf("read synchronous: %v", err)
	}
	if mode != 2 { // 0=OFF, 1=NORMAL, 2=FULL, 3=EXTRA
		t.Fatalf("synchronous = %d, want 2 (FULL)", mode)
	}
}

func TestSourceSampleDetectsSameSizeDrift(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	source, err := os.ReadFile(executable)
	if err != nil {
		t.Fatalf("read executable: %v", err)
	}
	binaryPath := filepath.Join(t.TempDir(), "fixture.bin")
	if err := os.WriteFile(binaryPath, source, 0o700); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	project, err := store.Import(context.Background(), binaryPath)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	defer project.Close()
	changed := append([]byte(nil), source...)
	changed[len(changed)/2] ^= 0xff
	if err := os.WriteFile(binaryPath, changed, 0o700); err != nil {
		t.Fatalf("write changed fixture: %v", err)
	}
	if _, err := project.sourceArtifact(context.Background()); !errors.Is(err, ErrInputChanged) {
		t.Fatalf("sourceArtifact error = %v, want ErrInputChanged", err)
	}
}
