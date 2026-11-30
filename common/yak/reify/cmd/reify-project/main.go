// Command reify-project imports a binary into a project database and queries
// symbols, functions, and lazily materialised layers from the command line.
//
//	reify-project import /path/to/binary
//	reify-project symbols <project-id> --contains main
//	reify-project show <project-id> main
//	reify-project stats <project-id>
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/project"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	command := os.Args[1]
	args := os.Args[2:]
	var err error
	switch command {
	case "import":
		err = runImport(args)
	case "list":
		err = runList(args)
	case "sections":
		err = runSections(args)
	case "symbols":
		err = runSymbols(args)
	case "functions":
		err = runFunctions(args)
	case "show":
		err = runShow(args)
	case "source":
		err = runSource(args)
	case "ssair":
		err = runSSAIR(args)
	case "address":
		err = runAddress(args)
	case "stats":
		err = runStats(args)
	case "help", "-h", "--help":
		usage()
	case "version":
		fmt.Println(project.AnalyzerVersion)
	default:
		err = fmt.Errorf("unknown command %q", command)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `reify-project - binary project metadata and lazy parse cache

usage:
  reify-project import <binary> [--store DIR] [--json]
  reify-project list [--store DIR] [--json]
  reify-project sections <project-id> [--json]
  reify-project symbols <project-id> [--name N|--contains S] [--kind K] [--imported|--local] [--limit N] [--cursor C] [--json]
  reify-project functions <project-id> [--name N|--contains S] [--limit N] [--cursor C] [--json]
  reify-project show <project-id> <name|address> [--json]
  reify-project source <project-id> <name|address> [--refresh] [--json]
  reify-project ssair <project-id> <name|address> [--json]
  reify-project address <project-id> <address> [--json]
  reify-project stats <project-id> [--json]

The project id is the binary sha256 printed by import. --store defaults to
$YAKIT_HOME/reify-projects or ~/yakit-projects/reify-projects.
`)
}

type commonFlags struct {
	store string
	json  bool
}

func parseCommon(name string, args []string) (*flag.FlagSet, *commonFlags, error) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	if err := parseInterspersed(flags, args); err != nil {
		return nil, nil, err
	}
	return flags, common, nil
}

// parseInterspersed accepts flags after positional arguments, which the
// standard flag package otherwise treats as positionals. The flag set knows
// which flags take a value, so the reorder is unambiguous.
func parseInterspersed(flags *flag.FlagSet, args []string) error {
	var flagArgs, positional []string
	for index := 0; index < len(args); index++ {
		argument := args[index]
		if !strings.HasPrefix(argument, "-") || argument == "-" {
			positional = append(positional, argument)
			continue
		}
		flagArgs = append(flagArgs, argument)
		name := strings.TrimLeft(argument, "-")
		if strings.Contains(name, "=") {
			continue
		}
		entry := flags.Lookup(name)
		if entry == nil {
			continue
		}
		if boolean, ok := entry.Value.(interface{ IsBoolFlag() bool }); ok && boolean.IsBoolFlag() {
			continue
		}
		if index+1 < len(args) {
			index++
			flagArgs = append(flagArgs, args[index])
		}
	}
	if err := flags.Parse(flagArgs); err != nil {
		return err
	}
	return flags.Parse(positional)
}

func printJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func openStore(dir string) (*project.Store, error) {
	return project.OpenStore(dir)
}

func runImport(args []string) error {
	flags, common, err := parseCommon("import", args)
	if err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("import needs exactly one binary path")
	}
	path, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return err
	}
	store, err := openStore(common.store)
	if err != nil {
		return err
	}
	started := time.Now()
	handle, err := store.Import(context.Background(), path)
	if err != nil {
		return err
	}
	defer handle.Close()
	elapsed := time.Since(started)
	stats, err := handle.Stats(context.Background())
	if err != nil {
		return err
	}
	if common.json {
		return printJSON(map[string]any{
			"project_id":     handle.ID(),
			"database_path":  handle.DatabasePath(),
			"database_bytes": stats.DatabaseBytes,
			"elapsed_ms":     elapsed.Milliseconds(),
			"import_millis":  handle.Binary().ImportMillis,
			"source_bytes":   handle.Binary().SourceSize,
			"format":         handle.Binary().Format,
			"architecture":   handle.Binary().Architecture,
			"sections":       stats.Sections,
			"symbols":        stats.Symbols,
			"functions":      stats.Functions,
			"relocations":    stats.Relocations,
			"peak_rss_kb":    peakRSSKB(),
		})
	}
	fmt.Printf("project:    %s\n", handle.ID())
	fmt.Printf("database:   %s (%s)\n", handle.DatabasePath(), humanBytes(stats.DatabaseBytes))
	fmt.Printf("binary:     %s (%s, %s/%s)\n", handle.Binary().Filename, humanBytes(handle.Binary().SourceSize),
		handle.Binary().Format, handle.Binary().Architecture)
	fmt.Printf("import:     %d ms (wall %d ms)\n", handle.Binary().ImportMillis, elapsed.Milliseconds())
	fmt.Printf("sections:   %d\nsymbols:    %d\nfunctions:  %d\nrelocations:%d\n",
		stats.Sections, stats.Symbols, stats.Functions, stats.Relocations)
	if rss := peakRSSKB(); rss > 0 {
		fmt.Printf("peak rss:   %s\n", humanBytes(rss*1024))
	}
	fmt.Println("\nnext: reify-project functions " + handle.ID())
	return nil
}

func runList(args []string) error {
	_, common, err := parseCommon("list", args)
	if err != nil {
		return err
	}
	store, err := openStore(common.store)
	if err != nil {
		return err
	}
	summaries, err := store.List(context.Background())
	if err != nil {
		return err
	}
	if common.json {
		return printJSON(summaries)
	}
	if len(summaries) == 0 {
		fmt.Println("no projects in", store.Dir())
		return nil
	}
	fmt.Printf("%-64s  %-24s  %8s  %8s  %8s\n", "PROJECT", "BINARY", "SYMBOLS", "FUNCS", "DB")
	for _, summary := range summaries {
		fmt.Printf("%-64s  %-24s  %8d  %8d  %8s\n", summary.ProjectID, truncate(summary.Binary.Filename, 24),
			summary.Binary.SymbolCount, summary.Binary.FunctionCount, humanBytes(summary.DatabaseBytes))
	}
	return nil
}

func withProject(common *commonFlags, args []string, needProject bool) (*project.Project, []string, error) {
	if needProject {
		if len(args) == 0 {
			return nil, nil, errors.New("a project id is required")
		}
		store, err := openStore(common.store)
		if err != nil {
			return nil, nil, err
		}
		handle, err := store.OpenID(context.Background(), args[0])
		if err != nil {
			return nil, nil, err
		}
		return handle, args[1:], nil
	}
	return nil, args, nil
}

func runSections(args []string) error {
	flags, common, err := parseCommon("sections", args)
	if err != nil {
		return err
	}
	handle, rest, err := withProject(common, flags.Args(), true)
	if err != nil {
		return err
	}
	defer handle.Close()
	if len(rest) != 0 {
		return errors.New("sections takes only a project id")
	}
	sections, err := handle.Sections(context.Background())
	if err != nil {
		return err
	}
	if common.json {
		return printJSON(sections)
	}
	fmt.Printf("%-24s  %-10s  %-10s  %-10s  %-10s  %s\n", "NAME", "VADDR", "FSIZE", "MSIZE", "FLAGS", "EXEC")
	for _, section := range sections {
		fmt.Printf("%-24s  0x%-8x  %-10d  %-10d  0x%-8x  %v\n", section.Name, section.VirtualAddress,
			section.FileSize, section.MemorySize, section.Flags, section.Executable)
	}
	return nil
}

func runSymbols(args []string) error {
	flags := flag.NewFlagSet("symbols", flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	name := flags.String("name", "", "exact name or mangled name")
	contains := flags.String("contains", "", "substring of the name")
	kind := flags.String("kind", "", "function | object | unknown")
	imported := flags.Bool("imported", false, "only imported symbols")
	local := flags.Bool("local", false, "only locally defined symbols")
	limit := flags.Int("limit", 100, "page size (max 1000)")
	cursor := flags.String("cursor", "", "cursor from a previous page")
	if err := parseInterspersed(flags, args); err != nil {
		return err
	}
	handle, rest, err := withProject(common, flags.Args(), true)
	if err != nil {
		return err
	}
	defer handle.Close()
	if len(rest) != 0 {
		return errors.New("symbols takes only a project id")
	}
	query := project.SymbolQuery{Limit: *limit, Cursor: *cursor, Name: *name, NameContains: *contains, Kind: *kind}
	if *imported && *local {
		return errors.New("--imported and --local are mutually exclusive")
	}
	if *imported {
		value := true
		query.Imported = &value
	}
	if *local {
		value := false
		query.Imported = &value
	}
	page, err := handle.Symbols(context.Background(), query)
	if err != nil {
		return err
	}
	if common.json {
		return printJSON(page)
	}
	fmt.Printf("%-10s  %-10s  %-10s  %-10s  %s\n", "ADDRESS", "SIZE", "KIND", "IMPORTED", "NAME")
	for _, symbol := range page.Items {
		fmt.Printf("0x%-8x  %-10d  %-10s  %-10v  %s\n", symbol.Address, symbol.Size, symbol.Kind, symbol.Imported, symbol.Name)
	}
	if page.NextCursor != "" {
		fmt.Println("next_cursor:", page.NextCursor)
	}
	return nil
}

func runFunctions(args []string) error {
	flags := flag.NewFlagSet("functions", flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	name := flags.String("name", "", "exact function name")
	contains := flags.String("contains", "", "substring of the function name")
	limit := flags.Int("limit", 100, "page size (max 1000)")
	cursor := flags.String("cursor", "", "cursor from a previous page")
	if err := parseInterspersed(flags, args); err != nil {
		return err
	}
	handle, rest, err := withProject(common, flags.Args(), true)
	if err != nil {
		return err
	}
	defer handle.Close()
	if len(rest) != 0 {
		return errors.New("functions takes only a project id")
	}
	page, err := handle.Functions(context.Background(), project.FunctionQuery{
		Limit: *limit, Cursor: *cursor, Name: *name, NameContains: *contains,
	})
	if err != nil {
		return err
	}
	if common.json {
		return printJSON(page)
	}
	fmt.Printf("%-10s  %-8s  %-8s  %-8s  %s\n", "ADDRESS", "SIZE", "ASM", "LOWIR", "NAME")
	for _, function := range page.Items {
		fmt.Printf("0x%-8x  %-8d  %-8v  %-8v  %s\n", function.Address, function.Size,
			function.Parsed.Assembly, function.Parsed.LowIR, function.Name)
	}
	if page.NextCursor != "" {
		fmt.Println("next_cursor:", page.NextCursor)
	}
	return nil
}

func runShow(args []string) error {
	flags, common, err := parseCommon("show", args)
	if err != nil {
		return err
	}
	handle, rest, err := withProject(common, flags.Args(), true)
	if err != nil {
		return err
	}
	defer handle.Close()
	if len(rest) != 1 {
		return errors.New("show needs a project id and a function name or address")
	}
	started := time.Now()
	view, err := handle.FunctionDetail(context.Background(), rest[0])
	if err != nil {
		return err
	}
	elapsed := time.Since(started)
	if common.json {
		payload := map[string]any{
			"view":        view,
			"elapsed_ms":  elapsed.Milliseconds(),
			"peak_rss_kb": peakRSSKB(),
		}
		return printJSON(payload)
	}
	fmt.Printf("function:  %s @ 0x%x (size %d, boundary %s)\n", view.Function.Name, view.Function.Address,
		view.Function.Size, view.Function.Boundary)
	fmt.Printf("assembly:  %d instructions, %d bytes decoded, %d bytes text (parse %d ms)\n", view.Assembly.InstructionCount,
		view.Assembly.ByteCount, view.Assembly.TextSize, view.Assembly.ParseMillis)
	fmt.Printf("lowir:     %d blocks, %d instructions, %d values (parse %d ms)\n", view.LowIR.BlockCount,
		view.LowIR.InstructionCount, view.LowIR.ValueCount, view.LowIR.ParseMillis)
	fmt.Printf("query:     %d ms, cache_hit=%v\n", elapsed.Milliseconds(), view.CacheHit)
	if rss := peakRSSKB(); rss > 0 {
		fmt.Printf("peak rss:  %s\n", humanBytes(rss*1024))
	}
	fmt.Println("\n--- assembly ---")
	fmt.Print(view.Assembly.Text)
	fmt.Println("\n--- lowir ---")
	for _, instruction := range view.LowIR.Instructions {
		fmt.Printf("  b%-3d 0x%-10x %s\n", instruction.BlockID, instruction.Address, instruction.Text)
	}
	if len(view.LowIR.Calls) > 0 {
		fmt.Println("\n--- calls ---")
		for _, call := range view.LowIR.Calls {
			fmt.Printf("  0x%-10x -> %s", call.InstructionSequence, call.Target)
			if call.TargetAddress != 0 {
				fmt.Printf(" (0x%x)", call.TargetAddress)
			}
			fmt.Println()
		}
	}
	return nil
}

func runSource(args []string) error {
	flags := flag.NewFlagSet("source", flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	refresh := flags.Bool("refresh", false, "render again even when a cached view exists")
	if err := parseInterspersed(flags, args); err != nil {
		return err
	}
	handle, rest, err := withProject(common, flags.Args(), true)
	if err != nil {
		return err
	}
	defer handle.Close()
	if len(rest) != 1 {
		return errors.New("source needs a project id and a function name or address")
	}
	var options []project.ViewOption
	if *refresh {
		options = append(options, project.WithForceRefresh())
	}
	started := time.Now()
	view, err := handle.Source(context.Background(), rest[0], options...)
	if err != nil {
		return err
	}
	elapsed := time.Since(started)
	if common.json {
		return printJSON(map[string]any{"view": view, "elapsed_ms": elapsed.Milliseconds(), "peak_rss_kb": peakRSSKB()})
	}
	fmt.Printf("source: %s (parse %d ms, cache_hit=%v, query %d ms)\n", view.View, view.ParseMillis, view.CacheHit, elapsed.Milliseconds())
	if rss := peakRSSKB(); rss > 0 {
		fmt.Printf("peak rss: %s\n", humanBytes(rss*1024))
	}
	fmt.Println(view.Text)
	return nil
}

func runSSAIR(args []string) error {
	flags, common, err := parseCommon("ssair", args)
	if err != nil {
		return err
	}
	handle, rest, err := withProject(common, flags.Args(), true)
	if err != nil {
		return err
	}
	defer handle.Close()
	if len(rest) != 1 {
		return errors.New("ssair needs a project id and a function name or address")
	}
	started := time.Now()
	view, err := handle.SSAIR(context.Background(), rest[0])
	if err != nil {
		return err
	}
	elapsed := time.Since(started)
	if common.json {
		return printJSON(map[string]any{"view": view, "elapsed_ms": elapsed.Milliseconds()})
	}
	fmt.Printf("ssair: rendered on demand, not stored (query %d ms)\n\n", elapsed.Milliseconds())
	fmt.Println(view.Text)
	return nil
}

func runAddress(args []string) error {
	flags, common, err := parseCommon("address", args)
	if err != nil {
		return err
	}
	handle, rest, err := withProject(common, flags.Args(), true)
	if err != nil {
		return err
	}
	defer handle.Close()
	if len(rest) != 1 {
		return errors.New("address needs a project id and an address")
	}
	address, err := parseAddress(rest[0])
	if err != nil {
		return err
	}
	mapping, err := handle.AddressMap(context.Background(), address)
	if err != nil {
		return err
	}
	if common.json {
		return printJSON(mapping)
	}
	fmt.Printf("address:    0x%x\n", mapping.Address)
	if mapping.Section != nil {
		fmt.Printf("section:    %s (vaddr 0x%x, file offset 0x%x)\n", mapping.Section.Name,
			mapping.Section.VirtualAddress, mapping.Section.FileOffset)
	}
	if mapping.FileOffset != nil {
		fmt.Printf("file off:   0x%x\n", *mapping.FileOffset)
	}
	if mapping.Function != nil {
		fmt.Printf("function:   %s (size %d)\n", mapping.Function.Name, mapping.Function.Size)
	}
	if mapping.Instruction != nil {
		fmt.Printf("instruction: 0x%x  %s\n", mapping.Instruction.Address, mapping.Instruction.Text)
	}
	if mapping.LowIRInstruction != nil {
		fmt.Printf("lowir:       %s\n", mapping.LowIRInstruction.Text)
	}
	return nil
}

func runStats(args []string) error {
	flags, common, err := parseCommon("stats", args)
	if err != nil {
		return err
	}
	handle, rest, err := withProject(common, flags.Args(), true)
	if err != nil {
		return err
	}
	defer handle.Close()
	if len(rest) != 0 {
		return errors.New("stats takes only a project id")
	}
	stats, err := handle.Stats(context.Background())
	if err != nil {
		return err
	}
	if common.json {
		return printJSON(map[string]any{"stats": stats, "process_peak_rss_kb": peakRSSKB()})
	}
	fmt.Printf("project:      %s\n", stats.ProjectID)
	fmt.Printf("database:     %s (%s, %d bytes)\n", stats.DatabasePath, humanBytes(stats.DatabaseBytes), stats.DatabaseBytes)
	fmt.Printf("versions:     analyzer=%s loader=%s schema=%d\n", stats.AnalyzerVersion, stats.LoaderVersion, stats.SchemaVersion)
	fmt.Printf("base:         %d sections, %d symbols, %d functions, %d relocations\n",
		stats.Sections, stats.Symbols, stats.Functions, stats.Relocations)
	fmt.Printf("assembly:     %d artifacts, %d instructions, %s text\n",
		stats.AssemblyArtifacts, stats.AssemblyInstructions, humanBytes(stats.AssemblyBytes))
	fmt.Printf("lowir:        %d artifacts, %d blocks, %d instructions, %d memory accesses, %d calls, %s text\n",
		stats.LowIRArtifacts, stats.LowIRBlocks, stats.LowIRInstructions, stats.MemoryAccesses, stats.Calls,
		humanBytes(stats.LowIRBytes))
	fmt.Printf("source:       %d views, %s\n", stats.SourceViews, humanBytes(stats.SourceViewBytes))
	fmt.Printf("payload:      %d blobs, %d chunks, %s raw\n", stats.PayloadBlobs, stats.PayloadChunks, humanBytes(stats.PayloadBytes))
	if rss := peakRSSKB(); rss > 0 {
		fmt.Printf("peak rss:     %s\n", humanBytes(rss*1024))
	}
	return nil
}

func parseAddress(value string) (uint64, error) {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "0x") || strings.HasPrefix(trimmed, "0X") {
		return strconv.ParseUint(trimmed[2:], 16, 64)
	}
	return strconv.ParseUint(trimmed, 10, 64)
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	if limit <= 1 {
		return value[:limit]
	}
	return value[:limit-1] + "~"
}

func humanBytes(value int64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	divider, exponent := int64(unit), 0
	for n := value / unit; n >= unit; n /= unit {
		divider *= unit
		exponent++
	}
	return fmt.Sprintf("%.1f %ciB", float64(value)/float64(divider), "KMGTPE"[exponent])
}

func peakRSSKB() int64 {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "VmHWM:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0
		}
		value, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0
		}
		return value
	}
	return 0
}
