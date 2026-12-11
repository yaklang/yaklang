package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/project"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func TestCLIProjectStoreUsesFunctionCache(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	store := t.TempDir()
	code, out, errOut := runCLI("inspect", "--store", store, "--json", path)
	if code != 0 || errOut != "" {
		t.Fatalf("inspect --store: %d %s", code, errOut)
	}
	var overview project.UnitPage
	if err := json.Unmarshal([]byte(out), &overview); err != nil {
		t.Fatal(err)
	}
	if len(overview.Units) == 0 {
		t.Fatal("inspect --store returned no functions")
	}
	var ref string
	for _, unit := range overview.Units {
		if unit.Size > 0 {
			ref = unit.UnitID
			break
		}
	}
	if ref == "" {
		t.Fatal("no bounded function in overview")
	}

	code, out, errOut = runCLI("lift", "--store", store, "--func", ref, "--mode", "asm", "--json", path)
	if code != 0 || errOut != "" {
		t.Fatalf("lift --store: %d %s", code, errOut)
	}
	var first project.LiftResult
	if err := json.Unmarshal([]byte(out), &first); err != nil {
		t.Fatal(err)
	}
	if first.UnitID != ref || first.CacheHit {
		t.Fatalf("first lift: %+v", first)
	}
	code, out, errOut = runCLI("lift", "--store", store, "--func", ref, "--mode", "asm", "--json", path)
	if code != 0 || errOut != "" {
		t.Fatalf("cached lift --store: %d %s", code, errOut)
	}
	var second project.LiftResult
	if err := json.Unmarshal([]byte(out), &second); err != nil {
		t.Fatal(err)
	}
	if !second.CacheHit {
		t.Fatalf("second lift did not hit cache: %+v", second)
	}
}

// buildProjectApp compiles a small non-PIE ELF fixture at dir/app.
func buildProjectApp(t *testing.T, dir, body string) string {
	t.Helper()
	binary := filepath.Join(dir, "app")
	src := filepath.Join(dir, "app.c")
	require.NoError(t, os.WriteFile(src, []byte(body), 0o600))
	out, err := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-o", binary, src).CombinedOutput()
	require.NoError(t, err, "gcc: %s", out)
	return binary
}

// TestCLIProjectSaveRejectsReplacedSource reproduces the TOCTOU a reviewer
// found: after a binary is replaced at its original path, exporting with the
// old project id must be refused, and it must not create a staged program or a
// link. Both the single-function and --all entries go through the same source
// check.
func TestCLIProjectSaveRejectsReplacedSource(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the fixture is an ELF binary")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	_, cleanup := isolatedCLIDB(t)
	defer cleanup()

	dir := t.TempDir()
	binary := buildProjectApp(t, dir, "int helper(int x) { return x + 1; }\nint main(void) { return helper(1); }\n")

	store := filepath.Join(dir, "store")
	code, _, errOut := runCLI("project", "import", binary, "--store", store)
	require.Zero(t, code, errOut)
	storeHandle, err := project.OpenStore(store)
	require.NoError(t, err)
	summaries, err := storeHandle.List(context.Background())
	require.NoError(t, err)
	require.Len(t, summaries, 1)
	projectID := summaries[0].ProjectID
	require.NotEmpty(t, projectID)

	// Export once while the file still matches, so the link count below has a
	// baseline and the fixture is proven to be exportable.
	code, _, errOut = runCLI("project", "save-ssa", projectID, "--store", store, "--function", "main", "--staged", "matched-fn")
	require.Zero(t, code, errOut)
	_, err = ssadb.GetProgram("matched-fn", "")
	require.NoError(t, err)

	// Replace the original path with a different build.
	buildProjectApp(t, dir, "int helper(int x) { return x * 9; }\nint main(void) { return helper(3); }\n")

	for _, testCase := range []struct {
		name   string
		staged string
		args   []string
	}{
		{"function", "replaced-fn", []string{"project", "save-ssa", projectID, "--store", store, "--function", "main", "--staged", "replaced-fn"}},
		{"all", "replaced-all", []string{"project", "save-ssa", projectID, "--store", store, "--all", "--staged", "replaced-all"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			code, _, errOut := runCLI(testCase.args...)
			require.NotZero(t, code, "the export must refuse a replaced source")
			require.Contains(t, errOut, "Reimport")
			_, err := ssadb.GetProgram(testCase.staged, "")
			require.Error(t, err, "no staged program may be written")
		})
	}

	handle, err := storeHandle.OpenID(context.Background(), projectID)
	require.NoError(t, err)
	defer handle.Close()
	db, err := sql.Open("sqlite3", handle.DatabasePath())
	require.NoError(t, err)
	defer db.Close()
	var links int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM ssadb_links`).Scan(&links))
	require.Equal(t, 1, links, "a refused export must not record a link")
}

// TestCLIProjectSaveRejectsOffSampleEdit covers the gap between the sampled
// fingerprint and the full sha256 identity: a file with the same size and
// mtime whose changed byte lies outside the first/middle/last sample windows
// must still be refused by both export entries, without a staged program or a
// project link.
func TestCLIProjectSaveRejectsOffSampleEdit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the fixture is an ELF binary")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	db, cleanup := isolatedCLIDB(t)
	defer cleanup()

	dir := t.TempDir()
	// The 64 KiB blob keeps the file well above three sample windows and puts
	// size/4 outside every sampled window.
	const source = `int helper(int x) { return x + 1; }
int blob[16384] = {1, 2, 3};
int main(void) { return helper(1); }
`
	binary := buildProjectApp(t, dir, source)

	store := filepath.Join(dir, "store")
	code, _, errOut := runCLI("project", "import", binary, "--store", store)
	require.Zero(t, code, errOut)
	storeHandle, err := project.OpenStore(store)
	require.NoError(t, err)
	summaries, err := storeHandle.List(context.Background())
	require.NoError(t, err)
	require.Len(t, summaries, 1)
	projectID := summaries[0].ProjectID
	require.NotEmpty(t, projectID)

	before, err := os.Stat(binary)
	require.NoError(t, err)
	size := before.Size()
	require.Greater(t, size, int64(3*4096), "the fixture must have gaps between the sample windows")
	offset := size / 4
	require.GreaterOrEqual(t, offset, int64(4096), "offset must pass the head window")
	require.Less(t, offset+1, size/2, "offset must stop before the middle window")

	// Flip one byte in place and restore the mtime, so size and mtime alone
	// cannot explain a refusal.
	file, err := os.OpenFile(binary, os.O_RDWR, 0)
	require.NoError(t, err)
	byteAt := make([]byte, 1)
	_, err = file.ReadAt(byteAt, offset)
	require.NoError(t, err)
	byteAt[0] ^= 0xff
	_, err = file.WriteAt(byteAt, offset)
	require.NoError(t, err)
	require.NoError(t, file.Close())
	require.NoError(t, os.Chtimes(binary, before.ModTime(), before.ModTime()))
	after, err := os.Stat(binary)
	require.NoError(t, err)
	require.Equal(t, size, after.Size())
	require.Equal(t, before.ModTime().UnixNano(), after.ModTime().UnixNano())

	for _, testCase := range []struct {
		name   string
		staged string
		args   []string
	}{
		{"function", "offsample-fn", []string{"project", "save-ssa", projectID, "--store", store, "--function", "main", "--staged", "offsample-fn"}},
		{"all", "offsample-all", []string{"project", "save-ssa", projectID, "--store", store, "--all", "--staged", "offsample-all"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			code, _, errOut := runCLI(testCase.args...)
			require.NotZero(t, code, "the export must refuse an off-sample edit")
			require.Contains(t, errOut, "Reimport")
			require.Contains(t, errOut, "full sha256")
			_, err := ssadb.GetProgram(testCase.staged, "")
			require.Error(t, err, "no staged program may be written")
		})
	}
	require.Zero(t, stagingProgramCount(t, db), "staging rows must not be written")

	handle, err := storeHandle.OpenID(context.Background(), projectID)
	require.NoError(t, err)
	defer handle.Close()
	sqlDB, err := sql.Open("sqlite3", handle.DatabasePath())
	require.NoError(t, err)
	defer sqlDB.Close()
	var links int
	require.NoError(t, sqlDB.QueryRow(`SELECT count(*) FROM ssadb_links`).Scan(&links))
	require.Zero(t, links, "a refused export must not record a link")
}
