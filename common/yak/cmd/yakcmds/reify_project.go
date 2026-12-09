// Command reify-project imports a binary into a project database and queries
// symbols, functions, and lazily materialised layers from the command line.
//
//	yak reify-project import /path/to/binary
//	yak reify-project index <project-id>
//	yak reify-project show <project-id> <unit-id|name|address>
//	yak reify-project lift <project-id> <unit-id|name|address> --mode lowir [--wait]
//	yak reify-project stats <project-id>
package yakcmds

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

	cli "github.com/yaklang/yaklang/common/urfavecli"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/project"
)

// ReifyProjectCommand is the `yak reify-project` subcommand. It reuses the
// project store implementation and does not ship a standalone executable.
var ReifyProjectCommand = &cli.Command{
	Name:            "reify-project",
	Aliases:         []string{"reify"},
	Usage:           "import, inspect, and lazily lift a binary project",
	SkipFlagParsing: true,
	Action: func(c *cli.Context) error {
		args := []string(c.Args())
		if len(args) == 0 {
			usage()
			return nil
		}
		return dispatchReifyProject(args)
	},
}

func dispatchReifyProject(args []string) error {
	command := args[0]
	rest := args[1:]
	switch command {
	case "import":
		return runImport(rest)
	case "reimport":
		return runReimport(rest)
	case "stream":
		return runStream(rest)
	case "save-ssa":
		return runSaveSSA(rest)
	case "list":
		return runList(rest)
	case "sections":
		return runSections(rest)
	case "symbols":
		return runSymbols(rest)
	case "functions":
		return runFunctions(rest)
	case "show":
		return runShow(rest)
	case "index":
		return runIndex(rest)
	case "lift":
		return runLift(rest)
	case "job":
		return runJobCommand(rest)
	case "worker":
		return runWorkerCommand(rest)
	case "source":
		return runSource(rest)
	case "ssair":
		return runSSAIR(rest)
	case "address":
		return runAddress(rest)
	case "stats":
		return runStats(rest)
	case "help", "-h", "--help":
		usage()
		return nil
	case "version":
		fmt.Println(project.AnalyzerVersion)
		return nil
	default:
		return fmt.Errorf("unknown command %q", command)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `yak reify-project - binary project metadata and lazy parse cache

usage:
  yak reify-project import <binary> [--store DIR] [--ephemeral] [--json]
  yak reify-project reimport <project-id> [--source PATH] [--store DIR] [--json]
  yak reify-project stream <binary> --mode asm|lowir|ssair|source [--output FILE] [--json]
  yak reify-project save-ssa <project-id> (--function REF | --all) [--staged NAME] [--fast] [--json]
  yak reify-project list [--store DIR] [--json]
  yak reify-project sections <project-id> [--json]
  yak reify-project symbols <project-id> [--name N|--contains S] [--kind K] [--imported|--local] [--limit N] [--cursor C] [--json]
  yak reify-project functions <project-id> [--name N|--contains S] [--limit N] [--cursor C] [--json]
  yak reify-project index <project-id> [--name N|--contains S] [--offset N|--cursor C] [--limit N] [--json]
  yak reify-project show <project-id> [--json]                 # file info + function list
  yak reify-project show <project-id> <unit-id|name|address> [--meta] [--json]  # one function content
  yak reify-project lift <project-id> <unit-id|name|address> --mode asm|lowir|source|ssair|all [--wait] [--json]
  yak reify-project lift --job <job-id> [--wait] [--json]
  yak reify-project job status|wait|result|cancel|list <project-id> [<job-id>] [--json]
  yak reify-project worker run|start|status|stop --store DIR [--project ID] [--once]
  yak reify-project source <project-id> <name|address> [--refresh] [--json]
  yak reify-project ssair <project-id> <name|address> [--json]
  yak reify-project address <project-id> <address> [--json]
  yak reify-project stats <project-id> [--json]

The project id is the binary sha256 printed by import. --store defaults to
$YAKIT_HOME/reify-projects or ~/yakit-projects/reify-projects.
`)
}

type commonFlags struct {
	store     string
	json      bool
	ephemeral bool
}

func parseCommon(name string, args []string) (*flag.FlagSet, *commonFlags, error) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	flags.BoolVar(&common.ephemeral, "ephemeral", false, "use a disposable temp project")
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
	var handle *project.Project
	if common.ephemeral {
		handle, err = store.OpenTemp(context.Background(), path)
	} else {
		handle, err = store.Import(context.Background(), path)
	}
	if err != nil {
		return err
	}
	if common.ephemeral {
		defer handle.CloseAndRemove()
	} else {
		defer handle.Close()
	}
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

func runReimport(args []string) error {
	flags := flag.NewFlagSet("reimport", flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	source := flags.String("source", "", "replacement binary path")
	if err := parseInterspersed(flags, args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("reimport needs exactly one project id")
	}
	store, err := openStore(common.store)
	if err != nil {
		return err
	}
	opts := []project.Option{}
	if *source != "" {
		opts = append(opts, project.WithSourcePath(*source))
	}
	handle, err := store.Reimport(context.Background(), flags.Arg(0), opts...)
	if err != nil {
		return err
	}
	defer handle.Close()
	if common.json {
		return printJSON(map[string]any{
			"project_id": handle.ID(), "database_path": handle.DatabasePath(),
			"source_path": handle.Binary().SourcePath, "source_bytes": handle.Binary().SourceSize,
			"import_millis": handle.Binary().ImportMillis,
		})
	}
	fmt.Printf("project: %s\ndatabase: %s\nsource: %s (%s)\nimport: %d ms\n",
		handle.ID(), handle.DatabasePath(), handle.Binary().SourcePath,
		humanBytes(handle.Binary().SourceSize), handle.Binary().ImportMillis)
	return nil
}

func runStream(args []string) error {
	flags := flag.NewFlagSet("stream", flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	modeName := flags.String("mode", "asm", "asm|lowir|ssair|source")
	output := flags.String("output", "-", "output file, or - for stdout")
	if err := parseInterspersed(flags, args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("stream needs exactly one binary path")
	}
	mode, err := reify.ParseMode(*modeName)
	if err != nil {
		return err
	}
	path, err := filepath.Abs(flags.Arg(0))
	if err != nil {
		return err
	}
	var writer *os.File
	if *output == "-" {
		writer = os.Stdout
	} else {
		writer, err = os.Create(*output)
		if err != nil {
			return err
		}
		defer writer.Close()
	}
	started := time.Now()
	result, err := project.LiftStream(context.Background(), path, writer, reify.WithMode(mode))
	if err != nil {
		return err
	}
	if common.json {
		return printJSON(map[string]any{
			"mode": result.Mode, "functions": result.Functions, "blocks": result.Blocks,
			"instructions": result.Instructions, "elapsed_ms": time.Since(started).Milliseconds(),
		})
	}
	fmt.Fprintf(os.Stderr, "stream: %s functions=%d blocks=%d instructions=%d wall=%dms\n",
		result.Mode, result.Functions, result.Blocks, result.Instructions, time.Since(started).Milliseconds())
	return nil
}

func runSaveSSA(args []string) error {
	flags := flag.NewFlagSet("save-ssa", flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	staged := flags.String("staged", "", "ssadb staged program name (default derived)")
	function := flags.String("function", "", "unit id, name, or address (one function)")
	all := flags.Bool("all", false, "save every function in the binary")
	fast := flags.Bool("fast", false, "skip whole-program interprocedural pre-pass")
	workers := flags.Int("workers", 0, "batch workers (0 picks default)")
	batch := flags.Int("batch", 0, "functions per batch (0 picks default)")
	if err := parseInterspersed(flags, args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("save-ssa needs exactly one project id")
	}
	if (*function == "") == !*all {
		return errors.New("save-ssa needs exactly one of --function REF or --all")
	}
	handle, _, err := withProject(common, flags.Args(), true)
	if err != nil {
		return err
	}
	defer handle.Close()
	options := []reify.Option{reify.WithMode(reify.ModeLowIR)}
	if *fast {
		options = append(options, reify.WithFast())
	}
	if *workers > 0 {
		options = append(options, reify.WithWorkers(*workers))
	}
	if *batch > 0 {
		options = append(options, reify.WithBatchSize(*batch))
	}
	name := strings.TrimSpace(*staged)
	if name == "" {
		if *all {
			name = "reify-" + handle.ID()[:12] + "-all"
		} else {
			function, err := handle.ResolveUnit(context.Background(), *function)
			if err != nil {
				return err
			}
			name = fmt.Sprintf("reify-%s-fn-%x", handle.ID()[:12], function.Address)
		}
	}
	started := time.Now()
	var result *reify.SaveResult
	if *all {
		result, err = project.SaveSSA(context.Background(), handle.Binary().SourcePath, name, options...)
		if err == nil {
			err = handle.RecordSSADBLink(context.Background(), "unit:program", result.ProgramName, "ssair")
		}
	} else {
		result, err = handle.SaveSSAForFunction(context.Background(), *function, name, options...)
	}
	if err != nil {
		return err
	}
	if common.json {
		return printJSON(map[string]any{
			"program": result.ProgramName, "functions": result.Functions, "blocks": result.Blocks,
			"instructions": result.Instructions, "values": result.Values,
			"scope":      map[string]any{"function": *function, "all": *all},
			"elapsed_ms": time.Since(started).Milliseconds(),
		})
	}
	fmt.Printf("program:     %s\nfunctions:   %d\nblocks:      %d\ninstructions:%d\nvalues:      %d\nwall:        %d ms\n",
		result.ProgramName, result.Functions, result.Blocks, result.Instructions, result.Values, time.Since(started).Milliseconds())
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
		fmt.Printf("%-64s  %-24s  %8d  %8d  %8s\n", summary.ProjectID, truncateReify(summary.Binary.Filename, 24),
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
	flags.BoolVar(&common.ephemeral, "ephemeral", false, "use a disposable temp project")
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
	flags.BoolVar(&common.ephemeral, "ephemeral", false, "use a disposable temp project")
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

func runSource(args []string) error {
	flags := flag.NewFlagSet("source", flag.ContinueOnError)
	common := &commonFlags{store: project.DefaultStoreDir()}
	flags.StringVar(&common.store, "store", common.store, "project store directory")
	flags.BoolVar(&common.json, "json", false, "emit JSON")
	flags.BoolVar(&common.ephemeral, "ephemeral", false, "use a disposable temp project")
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

func truncateReify(value string, limit int) string {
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
