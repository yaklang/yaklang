package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	cli "github.com/yaklang/urfavecli"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/project"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

type commandEnv struct {
	ctx    context.Context
	stdout io.Writer
	stderr io.Writer
}

func newCLIApp(env *commandEnv) *cli.App {
	app := cli.NewApp()
	app.Name = "reify"
	app.HelpName = "reify"
	app.Usage = "executable loading and program representation"
	app.Description = "Scope: file headers, target platforms, section metadata, AMD64 and ARM64 assembly, LowIR, YakSSA and source-like text.\nLoaders: ELF, PE and thin Mach-O. AMD64 and ARM64 have instruction decoders; other architectures are registered without decoders."
	app.Writer = env.stdout
	app.ErrWriter = env.stderr
	app.HideVersion = true
	app.ExitErrHandler = func(*cli.Context, error) {}
	app.Action = env.rootAction
	app.OnUsageError = usageErrorHandler
	app.Commands = []cli.Command{
		{
			Name:   "loaders",
			Usage:  "List loaders registered by file format",
			Flags:  []cli.Flag{jsonFlag()},
			Action: env.loaders,
		},
		{
			Name:   "parsers",
			Usage:  "List parsers registered by architecture",
			Flags:  []cli.Flag{jsonFlag()},
			Action: env.parsers,
		},
		{
			Name:      "inspect",
			Usage:     "Load headers and display the artifact, target and sections",
			ArgsUsage: "<file>",
			Flags: []cli.Flag{
				jsonFlag(),
				formatFlag(),
				cli.StringFlag{Name: "store", Usage: "Use a persistent project store; print file info and the first function page"},
			},
			Action: env.inspect,
		},
		{
			Name:      "check",
			Usage:     "Validate headers and report the selected loader and parser",
			ArgsUsage: "<file>",
			Flags:     outputFlags(),
			Action:    env.check,
		},
		{
			Name:      "calls",
			Usage:     "List decoded direct call edges for one function or the whole image",
			ArgsUsage: "<file>",
			Flags: []cli.Flag{
				jsonFlag(),
				cli.StringFlag{Name: "func", Usage: "Select one function by name, sub_0xADDR or @0xADDR"},
				cli.StringFlag{Name: "addr", Usage: "Select one function by address"},
				cli.IntFlag{Name: "depth", Value: 1, Usage: "Hops from the focus; 0 walks every hop"},
				cli.BoolFlag{Name: "reverse", Usage: "List callers instead of callees"},
				cli.BoolFlag{Name: "all", Usage: "List every edge in one pass"},
				formatFlag(),
			},
			Action: env.calls,
		},
		{
			Name:      "config",
			Usage:     "List the configuration files and the overrides the binary reads",
			ArgsUsage: "<file>",
			Flags: []cli.Flag{
				jsonFlag(),
				cli.BoolFlag{Name: "stack", Usage: "Report the configuration stack"},
				formatFlag(),
			},
			Action: env.config,
		},
		{
			Name:      "formats",
			Usage:     "Pair printf-family calls with their format string and argument values",
			ArgsUsage: "<file>",
			Flags: []cli.Flag{
				jsonFlag(),
				cli.StringFlag{Name: "func", Usage: "Scan one function by name, sub_0xADDR or @0xADDR"},
				formatFlag(),
			},
			Action: env.formats,
		},
		{
			Name:      "tables",
			Usage:     "Recover switch dispatch tables, their base and their targets",
			ArgsUsage: "<file>",
			Flags: []cli.Flag{
				jsonFlag(),
				cli.StringFlag{Name: "func", Usage: "Scan one function by name, sub_0xADDR or @0xADDR"},
				formatFlag(),
			},
			Action: env.tables,
		},
		{
			Name:      "dynamic",
			Usage:     "List imported libraries and symbols; --reachability joins them with the call graph",
			ArgsUsage: "<file>",
			Flags: []cli.Flag{
				jsonFlag(),
				cli.BoolFlag{Name: "reachability", Usage: "Report which imported functions are called, and from where"},
				cli.BoolFlag{Name: "unreachable", Usage: "With --reachability, list only imports without a call"},
				formatFlag(),
			},
			Action: env.dynamic,
		},
		{
			Name:      "managed",
			Usage:     "Inspect CLI metadata and CIL bytecode, or check every IL body",
			ArgsUsage: "<file>",
			Flags: []cli.Flag{
				jsonFlag(),
				formatFlag(),
				cli.BoolFlag{Name: "types", Usage: "List types"},
				cli.BoolFlag{Name: "methods", Usage: "List methods"},
				cli.StringFlag{Name: "type", Usage: "Show one type by full name"},
				cli.StringFlag{Name: "method", Usage: "Show one method by name or metadata token"},
				cli.BoolFlag{Name: "check", Usage: "Decode every IL body and report structural errors"},
				cli.IntFlag{Name: "limit", Value: 200, Usage: "Maximum rows to print; 0 lists all"},
				cli.StringFlag{Name: "mode", Usage: "Explicit mode: summary, types, methods, type, method or check"},
			},
			Action: env.managed,
		},
		{
			Name:      "strings",
			Usage:     "Decode one string with the detected language model",
			ArgsUsage: "<file>",
			Flags: []cli.Flag{
				jsonFlag(),
				cli.StringFlag{Name: "at", Usage: "Address or symbol of the bytes (C) or descriptor (Go/Rust)"},
				formatFlag(),
			},
			Action: env.strings,
		},
		{
			Name:      "lift",
			Usage:     "Decode a code region; --mode selects asm, lowir, ssair, source or all",
			ArgsUsage: "<file>",
			Flags: []cli.Flag{
				jsonFlag(),
				cli.StringFlag{Name: "asm-syntax", Value: "intel", Usage: "Assembly syntax: intel or att"},
				cli.StringFlag{Name: "func", Usage: "Select a function by symbol name"},
				cli.StringFlag{Name: "mode", Value: "asm", Usage: "Output mode: asm, lowir, ssair, source or all"},
				cli.BoolFlag{Name: "raw", Usage: "Print only the rendered text, without the report header"},
				cli.StringFlag{Name: "section", Value: ".text", Usage: "Section to lift when no address is given"},
				cli.StringFlag{Name: "address", Usage: "Start virtual address or symbol name"},
				cli.StringFlag{Name: "size", Usage: "Region size in bytes"},
				cli.StringFlag{Name: "lowir-pass", Usage: "Comma-separated LowIR pass names"},
				cli.StringFlag{Name: "ssa-pass", Usage: "Comma-separated SSA pass names"},
				cli.IntFlag{Name: "workers", Usage: "Parallel worker count for batch lifting (0 picks adaptive default)"},
				cli.IntFlag{Name: "batch-size", Usage: "Functions per streaming batch (0 picks the adaptive default)"},
				cli.BoolFlag{Name: "fast", Usage: "Skip whole-program inter-procedural pre-pass for faster streaming"},
				cli.BoolFlag{Name: "callees", Usage: "Append direct callees of --func to the program"},
				cli.BoolFlag{Name: "callers", Usage: "Append direct callers of --func to the program"},
				cli.StringFlag{Name: "data", Value: "auto", Usage: "Source data: auto (external above 64 KiB of initializer bytes), inline or external"},
				cli.BoolFlag{Name: "code-only", Usage: "Source: replace every data initializer with a one-line note"},
				cli.BoolFlag{Name: "class-scope", Usage: "Append every method of --func's C++ class and of its base classes"},
				cli.IntFlag{Name: "class-scope-limit", Usage: "Bound the number of class-scope methods"},
				cli.BoolFlag{Name: "no-structs", Usage: "Skip aggregate recovery and keep the streaming path"},
				cli.BoolFlag{Name: "c", Usage: "Print only recovered C declarations"},
				cli.IntFlag{Name: "min-fields", Value: 2, Usage: "Smallest recovered field count"},
				cli.StringFlag{Name: "language", Usage: "Source language hint: c, cpp, golang or rust"},
				cli.BoolFlag{Name: "summary", Usage: "Lift the whole input but print only the scope, counts and diagnostics"},
				formatFlag(),
				cli.StringFlag{Name: "store", Usage: "Use a persistent project store; lift one function and cache its layers"},
			},
			Action: env.lift,
		},
		{
			Name:      "save",
			Usage:     "Lift a file to SSA and save the program to ssadb",
			ArgsUsage: "<file>",
			Flags: []cli.Flag{
				cli.StringFlag{Name: "name", Usage: "ssadb program name (required)"},
				cli.BoolFlag{Name: "replace", Usage: "Replace an existing program after the new program is fully built"},
				cli.StringFlag{Name: "asm-syntax", Value: "intel", Usage: "Assembly syntax: intel or att"},
				cli.StringFlag{Name: "func", Usage: "Select a function by symbol name"},
				cli.StringFlag{Name: "section", Usage: "Section to lift when no address is given; empty lifts every region"},
				cli.StringFlag{Name: "address", Usage: "Start virtual address or symbol name"},
				cli.StringFlag{Name: "size", Usage: "Region size in bytes"},
				cli.StringFlag{Name: "lowir-pass", Usage: "Comma-separated LowIR pass names"},
				cli.StringFlag{Name: "ssa-pass", Usage: "Comma-separated SSA pass names"},
				cli.IntFlag{Name: "workers", Usage: "Parallel worker count for batch lifting (0 picks adaptive default)"},
				cli.IntFlag{Name: "batch-size", Usage: "Functions per streaming batch (0 picks the adaptive default)"},
				cli.BoolFlag{Name: "fast", Usage: "Skip whole-program inter-procedural pre-pass for faster saving"},
				formatFlag(),
			},
			Action: env.save,
		},
		{
			Name:      "audit",
			Usage:     "Run a syntaxflow rule against a lifted file or a saved program",
			ArgsUsage: "<file> <syntaxflow> | --program <name> <syntaxflow>",
			Flags: []cli.Flag{
				cli.StringFlag{Name: "program", Usage: "ssadb program name; omit it to audit a file"},
				cli.StringFlag{Name: "db", Usage: "SSA database path for --program; empty uses the default YAKIT_HOME database"},
				cli.StringFlag{Name: "rule", Usage: "SyntaxFlow rule text; alternatively pass it as the last argument"},
				cli.StringFlag{Name: "asm-syntax", Value: "intel", Usage: "Assembly syntax: intel or att"},
				cli.StringFlag{Name: "func", Usage: "Select a function by symbol name"},
				cli.StringFlag{Name: "section", Usage: "Section to lift when no address is given; empty lifts every region"},
				cli.StringFlag{Name: "address", Usage: "Start virtual address or symbol name"},
				cli.StringFlag{Name: "size", Usage: "Region size in bytes"},
				cli.StringFlag{Name: "lowir-pass", Usage: "Comma-separated LowIR pass names"},
				cli.StringFlag{Name: "ssa-pass", Usage: "Comma-separated SSA pass names"},
				formatFlag(),
				jsonFlag(),
			},
			Action: env.audit,
		},
		projectCommand,
	}
	for index := range app.Commands {
		app.Commands[index].OnUsageError = usageErrorHandler
	}
	return app
}

// formatFlag forces one loader. A COM image has no header magic, so the format
// cannot be detected and the caller must name it.
func formatFlag() cli.Flag {
	return cli.StringFlag{Name: "format", Usage: "Force one loader by format name (elf, pe, macho, coff, archive, mz)"}
}

func jsonFlag() cli.Flag {
	return cli.BoolFlag{Name: "json", Usage: "Emit JSON"}
}

// outputFlags are the flags every command that reports an artifact accepts.
func outputFlags() []cli.Flag {
	return []cli.Flag{jsonFlag(), formatFlag()}
}

func usageErrorHandler(_ *cli.Context, err error, _ bool) error {
	return cli.NewExitError(err, 2)
}

func (e *commandEnv) rootAction(c *cli.Context) error {
	if c.Args().Present() {
		return cli.NewExitError(fmt.Sprintf("unknown command %q", c.Args().First()), 2)
	}
	return cli.ShowAppHelp(c)
}

func (e *commandEnv) loaders(c *cli.Context) error {
	if c.NArg() != 0 {
		return cli.NewExitError("loaders takes no file arguments", 2)
	}
	infos := reify.Loaders()
	if c.Bool("json") {
		return writeJSON(e.stdout, infos)
	}
	var text bytes.Buffer
	w := tabwriter.NewWriter(&text, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "KIND\tNAME\tDESCRIPTION")
	for _, info := range infos {
		fmt.Fprintf(w, "%s\t%s\t%s\n", info.Kind, info.Name, info.Description)
	}
	_ = w.Flush()
	_, err := io.Copy(e.stdout, &text)
	return err
}

func (e *commandEnv) parsers(c *cli.Context) error {
	if c.NArg() != 0 {
		return cli.NewExitError("parsers takes no file arguments", 2)
	}
	infos := reify.Parsers()
	if c.Bool("json") {
		return writeJSON(e.stdout, infos)
	}
	var text bytes.Buffer
	w := tabwriter.NewWriter(&text, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "KIND\tNAME\tDECODER")
	for _, info := range infos {
		fmt.Fprintf(w, "%s\t%s\t%s\n", info.Kind, info.Name, decoderState(info.Available))
	}
	_ = w.Flush()
	_, err := io.Copy(e.stdout, &text)
	return err
}

func (e *commandEnv) inspect(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("inspect requires exactly one file", 2)
	}
	if strings.TrimSpace(c.String("store")) != "" {
		return e.inspectProject(c)
	}
	var options []reify.Option
	if c.IsSet("format") {
		options = append(options, reify.WithFormat(c.String("format")))
	}
	artifact, parser, err := reify.Inspect(e.ctx, c.Args().First(), options...)
	if err != nil {
		return err
	}
	defer func() { _ = artifact.Close() }()
	if c.Bool("json") {
		return writeInspectionJSON(e.stdout, inspectionReport{Scope: "metadata-only", Artifact: artifact, Parser: parser})
	}
	var text bytes.Buffer
	fmt.Fprintln(&text, "Scope: metadata only; no disassembly or SSA")
	fmt.Fprintf(&text, "Input: %q\nSize: %d bytes\nLoader: %s\nFormat: %s\nKind: %s\n", artifact.Origin.Name, artifact.Origin.Size, artifact.Loader.Name(), artifact.Format, artifact.Kind)
	fmt.Fprintf(&text, "Target: %s\n", targetSummary(artifact.Target))
	fmt.Fprintf(&text, "Parser: %s\n", parserSummary(parser))
	reify.WriteLanguage(&text, artifact.Language)
	reify.WriteManaged(&text, artifact.Managed)
	if image := artifact.Image; image != nil {
		fmt.Fprintf(&text, "Object: %s\n", image.ObjectType)
		if entry, present := image.EntryPoint(); present {
			fmt.Fprintf(&text, "Header entry: 0x%x\n", entry)
		} else {
			fmt.Fprintln(&text, "Header entry: not reported")
		}
		w := tabwriter.NewWriter(&text, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "SECTION\tFILE OFFSET\tFILE SIZE\tVIRTUAL ADDRESS\tMEMORY SIZE")
		for _, section := range image.Sections {
			fmt.Fprintf(w, "%q\t0x%x\t0x%x\t0x%x\t0x%x\n", section.Name, section.FileOffset, section.FileSize, section.VirtualAddress, section.MemorySize)
		}
		_ = w.Flush()
	}
	for _, diagnostic := range artifact.Diagnostics {
		fmt.Fprintf(&text, "Note [%s]: %s\n", diagnostic.Code, diagnostic.Message)
	}
	_, err = io.Copy(e.stdout, &text)
	return err
}

func (e *commandEnv) strings(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("strings requires exactly one file", 2)
	}
	if !c.IsSet("at") {
		return cli.NewExitError("strings requires --at", 2)
	}
	var options []reify.Option
	if c.IsSet("format") {
		options = append(options, reify.WithFormat(c.String("format")))
	}
	artifact, _, err := reify.Inspect(e.ctx, c.Args().First(), options...)
	if err != nil {
		return err
	}
	defer func() { _ = artifact.Close() }()
	if artifact.Language == nil || artifact.Language.Strings == nil {
		return cli.NewExitError("strings: this artifact has no string model", 1)
	}
	address, err := stringAddress(artifact, c.String("at"))
	if err != nil {
		return err
	}
	value, err := artifact.Language.Strings.Decode(artifact, address)
	if err != nil {
		return err
	}
	if c.Bool("json") {
		return writeJSON(e.stdout, stringReport{Scope: "one string", Address: address,
			Layout: artifact.Language.Strings.Layout, Encoding: artifact.Language.Strings.Encoding, Value: value})
	}
	var text bytes.Buffer
	fmt.Fprintf(&text, "Scope: one string\n")
	fmt.Fprintf(&text, "Input: %q\n", artifact.Origin.Name)
	reify.WriteLanguage(&text, artifact.Language)
	fmt.Fprintf(&text, "Address: 0x%x\n", address)
	fmt.Fprintf(&text, "Value: %q\n", value)
	_, err = io.Copy(e.stdout, &text)
	return err
}

type stringReport struct {
	Scope    string              `json:"scope"`
	Address  uint64              `json:"address"`
	Layout   core.StringLayout   `json:"layout"`
	Encoding core.StringEncoding `json:"encoding"`
	Value    string              `json:"value"`
}

func stringAddress(artifact *core.Artifact, text string) (uint64, error) {
	if value, err := parseAddress(text); err == nil {
		return value, nil
	}
	if artifact.Image != nil {
		if entry, ok := artifact.Image.SymbolByName(text); ok && !entry.Imported {
			return entry.Address, nil
		}
	}
	return 0, cli.NewExitError(fmt.Sprintf("strings: unknown address %q", text), 2)
}

func parseAddress(text string) (uint64, error) {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "0x") || strings.HasPrefix(text, "0X") {
		return strconv.ParseUint(text[2:], 16, 64)
	}
	if value, err := strconv.ParseUint(text, 10, 64); err == nil {
		return value, nil
	}
	return strconv.ParseUint(text, 16, 64)
}

func (e *commandEnv) check(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("check requires exactly one file", 2)
	}
	var options []reify.Option
	if c.IsSet("format") {
		options = append(options, reify.WithFormat(c.String("format")))
	}
	result, err := reify.Check(e.ctx, c.Args().First(), options...)
	if err != nil {
		return err
	}
	if c.Bool("json") {
		return writeJSON(e.stdout, checkReport{Scope: "metadata-only", Check: result})
	}
	var text bytes.Buffer
	fmt.Fprintf(&text, "Header check passed: %q (%s)\n", result.Path, result.Format)
	fmt.Fprintf(&text, "Loader: %s\n", result.Loader.Name)
	fmt.Fprintf(&text, "Kind: %s\n", result.Kind)
	fmt.Fprintf(&text, "Target: %s\n", targetSummary(result.Target))
	fmt.Fprintf(&text, "Parser: %s\n", parserSummary(result.Parser))
	fmt.Fprintf(&text, "Sections: %d\n", result.Sections)
	if managed := result.Managed; managed != nil {
		fmt.Fprintf(&text, "Managed: %s, runtime %s, metadata %s\n", managed.Runtime, managed.RuntimeVersion, managed.MetadataVersion)
		if managed.Assembly != "" {
			fmt.Fprintf(&text, "Managed assembly: %s\n", managed.Assembly)
		}
		fmt.Fprintf(&text, "Managed types: %d; methods: %d (IL %d)\n", managed.Types, managed.Methods, managed.ILMethods)
	}
	for _, diagnostic := range result.Diagnostics {
		fmt.Fprintf(&text, "Note [%s]: %s\n", diagnostic.Code, diagnostic.Message)
	}
	fmt.Fprintln(&text, "No instructions or SSA were checked.")
	_, err = io.Copy(e.stdout, &text)
	return err
}

type auditReport struct {
	Program string   `json:"program"`
	Rule    string   `json:"rule"`
	Result  string   `json:"result"`
	Errors  []string `json:"errors,omitempty"`
}

// save lifts a binary into YakSSA on the ssadb write cache and keeps the
// program under --name. It is the producer half of the audit loop; audit is the
// consumer half.
//
// The lift writes to a staging program name. Only after the lift and the cache
// flush succeed does the staging program replace --name in one transaction, so
// a bad flag, unreadable file or lift failure leaves the old program intact.
func (e *commandEnv) save(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("save requires exactly one file", 2)
	}
	name := strings.TrimSpace(c.String("name"))
	if name == "" {
		return cli.NewExitError("save requires --name", 2)
	}
	replace := c.Bool("replace")
	_, err := ssadb.GetProgram(name, "")
	switch {
	case err == nil:
		if !replace {
			return cli.NewExitError(fmt.Sprintf("program %q already exists (use --replace)", name), 2)
		}
	case errors.Is(err, gorm.ErrRecordNotFound):
		// A new name is fine. Finalize rechecks under the transaction.
	case err != nil:
		return fmt.Errorf("inspect program %q: %w", name, err)
	}
	options, err := liftOptions(c, reify.ModeSSAIR)
	if err != nil {
		return err
	}
	if progOpt, finishProg := ttyProgress(e.stderr); progOpt != nil {
		defer finishProg()
		options = append(options, progOpt)
	}
	staged := "reify-staging-" + uuid.NewString()
	options = append(options, reify.WithProgramName(staged))
	result, err := reify.Save(e.ctx, c.Args().First(), staged, options...)
	if err != nil {
		return discardStagedProgram(nil, staged, err)
	}
	if err := ssadb.FinalizeStagedProgramChecked(ssadb.GetDB(), staged, name, replace); err != nil {
		return discardStagedProgram(nil, staged, err)
	}
	fmt.Fprintf(e.stdout, "Program: %s\n", name)
	fmt.Fprintf(e.stdout, "Functions: %d\n", result.Functions)
	fmt.Fprintf(e.stdout, "Blocks: %d\n", result.Blocks)
	fmt.Fprintf(e.stdout, "Values: %d\n", result.Values)
	fmt.Fprintf(e.stdout, "Query: reify audit --program %s '<syntaxflow>'\n", name)
	return nil
}

// discardStagedProgram closes a cache that never reached the final flush and
// removes the staging rows. A cleanup failure is reported together with the
// original error, because leaving either an open writer or unreachable rows is
// part of the failure the caller must see.
func discardStagedProgram(program *ssa.Program, staged string, cause error) error {
	if program != nil && program.Cache != nil && !program.Cache.IsClosed() {
		program.Cache.CloseWithoutSave()
	}
	err := ssadb.DeleteProgramChecked(ssadb.GetDB(), staged)
	if err != nil {
		return errors.Join(cause, fmt.Errorf("discard staging program %q: %w", staged, err))
	}
	return cause
}

// liftOptions collects the loader, region and pass flags shared by lift, save
// and the file form of audit. The caller selects the mode and, for save, the
// persistence options.
func liftOptions(c *cli.Context, mode reify.Mode) ([]reify.Option, error) {
	syntax, err := reify.ParseAsmSyntax(c.String("asm-syntax"))
	if err != nil {
		return nil, cli.NewExitError(err, 2)
	}
	address, size, function := c.String("address"), c.String("size"), c.String("func")
	if function != "" && (address != "" || size != "") {
		return nil, cli.NewExitError("--func cannot be combined with --address or --size", 2)
	}
	options := []reify.Option{
		reify.WithMode(mode),
		reify.WithAsmSyntax(syntax),
	}
	if c.IsSet("section") {
		options = append(options, reify.WithSection(c.String("section")))
	}
	if address != "" || size != "" {
		options = append(options, reify.WithAddress(address, size))
	}
	if function != "" {
		options = append(options, reify.WithFunction(function))
	}
	// Aggregate recovery needs the callee bodies to see a parameter that points
	// at the caller's frame. A focused --func lift expands them by default, and
	// --callees forces the expansion for the other modes.
	programMode := mode == reify.ModeSSAIR || mode == reify.ModeSource || mode == reify.ModeAll
	if c.Bool("callees") || (function != "" && programMode && !c.Bool("no-structs")) {
		options = append(options, reify.WithCallees(true))
	}
	if c.Bool("callers") {
		options = append(options, reify.WithCallers(true))
	}
	if c.Bool("code-only") {
		options = append(options, reify.WithCodeOnly())
	}
	if c.Bool("class-scope") {
		options = append(options, reify.WithClassScope(true))
	}
	if c.IsSet("class-scope-limit") {
		options = append(options, reify.WithClassScopeLimit(c.Int("class-scope-limit")))
	}
	if c.IsSet("format") {
		options = append(options, reify.WithFormat(c.String("format")))
	}
	if passes := splitPassNames(c.String("lowir-pass")); len(passes) > 0 {
		options = append(options, reify.WithLowIRPasses(passes...))
	}
	if passes := splitPassNames(c.String("ssa-pass")); len(passes) > 0 {
		options = append(options, reify.WithSSAPasses(passes...))
	}
	if workers := c.Int("workers"); workers > 0 {
		options = append(options, reify.WithWorkers(workers))
	}
	if batchSize := c.Int("batch-size"); batchSize > 0 {
		options = append(options, reify.WithBatchSize(batchSize))
	}
	if c.Bool("fast") {
		options = append(options, reify.WithFast())
	}
	return options, nil
}

// audit runs one syntaxflow rule over either a freshly lifted file or a
// program loaded from ssadb. The file form keeps the SSA in memory; the
// --program form reads the stored instructions and optionally opens a
// specific SSA database.
func (e *commandEnv) audit(c *cli.Context) error {
	name := strings.TrimSpace(c.String("program"))
	var (
		file string
		rule string
	)
	if name != "" {
		if c.NArg() > 1 {
			return cli.NewExitError("audit --program accepts one syntaxflow argument", 2)
		}
		if c.NArg() == 1 {
			rule = strings.TrimSpace(c.Args().Get(0))
		}
	} else {
		if c.NArg() < 1 || c.NArg() > 2 {
			return cli.NewExitError("audit requires a file and a syntaxflow rule", 2)
		}
		file = c.Args().First()
		if c.NArg() == 2 {
			rule = strings.TrimSpace(c.Args().Get(1))
		}
	}
	if rule != "" && strings.TrimSpace(c.String("rule")) != "" {
		return cli.NewExitError("use either an argument or --rule, not both", 2)
	}
	if rule == "" {
		rule = strings.TrimSpace(c.String("rule"))
	}
	if rule == "" {
		return cli.NewExitError("audit requires a syntaxflow rule", 2)
	}
	if name == "" && c.IsSet("db") {
		return cli.NewExitError("--db requires --program", 2)
	}

	var (
		program     *ssaapi.Program
		programName string
		err         error
	)
	if name != "" {
		if dbPath := strings.TrimSpace(c.String("db")); dbPath != "" {
			database, openErr := consts.CreateSSAProjectDatabase(consts.SQLiteExtend, dbPath)
			if openErr != nil {
				return openErr
			}
			ssadb.SetDB(database)
		}
		program, err = ssaapi.FromDatabase(name)
		if err != nil {
			return err
		}
		programName = name
	} else {
		options, optionErr := liftOptions(c, reify.ModeSSAIR)
		if optionErr != nil {
			return optionErr
		}
		options = append(options, reify.WithDiscardIR(), reify.WithSkipText())
		lifted, liftErr := reify.Lift(e.ctx, file, options...)
		if liftErr != nil {
			return liftErr
		}
		defer func() { _ = lifted.Close() }()
		if lifted.Program == nil {
			return cli.NewExitError("lift produced no SSA program", 1)
		}
		lifted.Program.FlushInstruction()
		program = ssaapi.NewProgram(lifted.Program, nil)
		programName = lifted.ProgramName
	}

	result, err := program.SyntaxFlowWithError(rule)
	if err != nil {
		return err
	}
	report := auditReport{Program: programName, Rule: rule, Result: result.String(), Errors: result.GetErrors()}
	if c.Bool("json") {
		return writeJSON(e.stdout, report)
	}
	fmt.Fprintf(e.stdout, "Program: %s\n", report.Program)
	fmt.Fprint(e.stdout, report.Result)
	return nil
}

func (e *commandEnv) lift(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("lift requires exactly one file", 2)
	}
	mode, err := reify.ParseMode(c.String("mode"))
	if err != nil {
		return cli.NewExitError(err, 2)
	}
	if strings.TrimSpace(c.String("store")) != "" {
		return e.liftProject(c, mode)
	}
	hasProgram := mode == reify.ModeSSAIR || mode == reify.ModeSource || mode == reify.ModeAll
	if c.Bool("c") && !hasProgram {
		// Declarations need the SSA program; the default asm mode has none.
		mode = reify.ModeSSAIR
		hasProgram = true
	}
	wantStructs := hasProgram && !c.Bool("no-structs")
	if c.Bool("c") {
		if c.Bool("no-structs") {
			return cli.NewExitError("--c cannot be combined with --no-structs", 2)
		}
		wantStructs = true
	}
	options, err := liftOptions(c, mode)
	if err != nil {
		return err
	}
	switch c.String("data") {
	case "auto":
	case "inline":
		options = append(options, reify.WithInlineData())
	case "external":
		options = append(options, reify.WithExternalData())
	default:
		return cli.NewExitError("--data must be auto, inline or external", 2)
	}
	// The source renderer and aggregate recovery need the whole program, and
	// callee expansion happens after the full LowIR parse, so none can stream.
	if !c.Bool("json") && !wantStructs && !c.Bool("callees") && mode != reify.ModeAll && mode != reify.ModeSource {
		streamOptions := append([]reify.Option(nil), options...)
		if progOpt, finishProg := ttyProgress(e.stderr); progOpt != nil {
			defer finishProg()
			streamOptions = append(streamOptions, progOpt)
		}
		// A summary run still lifts the whole input, but the per-instruction
		// body would otherwise dominate both the wall time and the output size
		// of a directory-wide regression scan.
		summary := c.Bool("summary")
		body := e.stdout
		var headerText bytes.Buffer
		if summary {
			body = io.Discard
			streamOptions = append(streamOptions, reify.WithSkipText())
		}
		streamOptions = append(streamOptions, reify.WithBeforeStream(func(w io.Writer, header reify.StreamHeader) error {
			target := w
			if summary {
				target = &headerText
			}
			arch := string(header.Target.Architecture)
			switch header.Mode {
			case reify.ModeASM:
				fmt.Fprintf(target, "Scope: %s assembly\n", arch)
			case reify.ModeLowIR:
				fmt.Fprintf(target, "Scope: %s LowIR\n", arch)
			case reify.ModeSSAIR:
				fmt.Fprintf(target, "Scope: %s SSair\n", arch)
			case reify.ModeSource:
				fmt.Fprintf(target, "Scope: %s source\n", arch)
			}
			fmt.Fprintf(target, "Region: address=0x%x size=%d\n", header.Region.Address, header.Region.Size)
			if header.Mode != reify.ModeASM {
				reify.WriteBoundaryStats(target, header.BoundaryStats)
			}
			return nil
		}))
		streamed, err := reify.LiftStream(e.ctx, c.Args().First(), body, streamOptions...)
		if err != nil {
			return err
		}
		var tail bytes.Buffer
		switch streamed.Mode {
		case reify.ModeASM:
			fmt.Fprintf(&tail, "Instructions: %d\n", streamed.Instructions)
			fmt.Fprintf(&tail, "Diagnostics: %d\n", len(streamed.Diagnostics))
		case reify.ModeLowIR:
			fmt.Fprintf(&tail, "Functions: %d\n", streamed.Functions)
			fmt.Fprintf(&tail, "Blocks: %d\n", streamed.Blocks)
			fmt.Fprintf(&tail, "Instructions: %d\n", streamed.Instructions)
			fmt.Fprintf(&tail, "Values: %d\n", streamed.Values)
			fmt.Fprintf(&tail, "Diagnostics: %d\n", len(streamed.Diagnostics))
		case reify.ModeSSAIR, reify.ModeSource:
			fmt.Fprintf(&tail, "Functions: %d\n", streamed.Functions)
			fmt.Fprintf(&tail, "Diagnostics: %d\n", len(streamed.Diagnostics))
		}
		if summary {
			_, err = io.Copy(e.stdout, &headerText)
			if err != nil {
				return err
			}
		}
		reify.WriteLanguage(&tail, streamed.Language)
		for _, diagnostic := range streamed.Diagnostics {
			fmt.Fprintf(&tail, "Note [%s]: %s\n", diagnostic.Code, diagnostic.Message)
		}
		_, err = io.Copy(e.stdout, &tail)
		return err
	}

	result, err := reify.Lift(e.ctx, c.Args().First(), options...)
	if err != nil {
		return err
	}
	defer func() { _ = result.Close() }()

	report := liftReport{
		Scope:         scopeFor(result, mode),
		Mode:          string(mode),
		Region:        result.Region,
		Assembly:      result.Assembly,
		Instructions:  result.Instructions,
		IR:            result.IR,
		SSAIR:         result.SSAIR,
		Source:        result.Source,
		Diagnostics:   result.Diagnostics,
		Partial:       result.Partial,
		BoundaryStats: result.BoundaryStats,
	}
	var layouts *recoveredLayouts
	if wantStructs {
		layouts, err = recoverLiftLayouts(e.ctx, result, c.String("language"), c.Int("min-fields"))
		if err != nil {
			return err
		}
		report.Structs = layouts.Structs
		report.Stack = layouts.Stack
		report.StructCSource = renderLayouts(layouts)
		report.Partial = report.Partial || layouts.Partial
		for _, diagnostic := range layouts.Diagnostics {
			report.Diagnostics = append(report.Diagnostics, core.Diagnostic{Code: diagnostic.Code, Message: diagnostic.Message})
		}
	}
	if c.Bool("json") {
		return writeJSON(e.stdout, report)
	}
	bw := bufio.NewWriterSize(e.stdout, 256*1024)
	if c.Bool("c") {
		if _, err := io.WriteString(bw, report.StructCSource); err != nil {
			return err
		}
		return bw.Flush()
	}
	if c.Bool("raw") && mode == reify.ModeSource {
		if _, err := io.WriteString(bw, result.Source); err != nil {
			return err
		}
		return bw.Flush()
	}
	if err := writeLiftText(bw, result, layouts); err != nil {
		return err
	}
	return bw.Flush()
}

func (e *commandEnv) inspectProject(c *cli.Context) error {
	store, err := project.OpenStore(c.String("store"))
	if err != nil {
		return err
	}
	handle, err := store.Import(e.ctx, c.Args().First())
	if err != nil {
		return err
	}
	defer handle.Close()
	page, err := handle.Overview(e.ctx)
	if err != nil {
		return err
	}
	if c.Bool("json") {
		return writeJSON(e.stdout, page)
	}
	fmt.Fprintf(e.stdout, "Project: %s\n", page.TargetID)
	fmt.Fprintf(e.stdout, "Binary:  %s (%d bytes)\n", page.Binary.SourcePath, page.Binary.SourceSize)
	fmt.Fprintf(e.stdout, "Format:  %s %s/%s %d-bit %s\n", page.Binary.Format, page.Binary.OS,
		page.Binary.Architecture, page.Binary.Bits, page.Binary.ByteOrder)
	fmt.Fprintf(e.stdout, "Sections: %d\n", len(page.Sections))
	fmt.Fprintln(e.stdout, "Functions:")
	for _, unit := range page.Units {
		fmt.Fprintf(e.stdout, "  %s  %s  %d bytes\n", unit.UnitID, unit.Name, unit.Size)
	}
	fmt.Fprintf(e.stdout, "Page: offset=%d limit=%d returned=%d has_more=%v\n", page.Page.Offset,
		page.Page.Limit, page.Page.Returned, page.Page.HasMore)
	return nil
}

func (e *commandEnv) liftProject(c *cli.Context, mode reify.Mode) error {
	ref := strings.TrimSpace(c.String("func"))
	if ref == "" {
		ref = strings.TrimSpace(c.String("address"))
	}
	if ref == "" {
		return cli.NewExitError("--store needs --func or --address to select one function", 2)
	}
	if c.String("func") != "" && c.String("address") != "" {
		return cli.NewExitError("--func cannot be combined with --address", 2)
	}
	if strings.TrimSpace(c.String("size")) != "" || c.IsSet("section") {
		return cli.NewExitError("--store supports one function, not --size or --section", 2)
	}
	store, err := project.OpenStore(c.String("store"))
	if err != nil {
		return err
	}
	handle, err := store.Import(e.ctx, c.Args().First())
	if err != nil {
		return err
	}
	defer handle.Close()
	result, err := handle.Lift(e.ctx, ref, project.LiftMode(mode))
	if err != nil {
		return err
	}
	if c.Bool("json") {
		return writeJSON(e.stdout, result)
	}
	return writeLiftResult(e.stdout, result)
}

func ttyProgress(w io.Writer) (reify.Option, func()) {
	f, ok := w.(*os.File)
	if !ok {
		return nil, func() {}
	}
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return nil, func() {}
	}
	var (
		mu       sync.Mutex
		lastTick time.Time
		shown    bool
	)
	opt := reify.WithProgress(func(p reify.ProgressInfo) {
		if p.Total <= 0 {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if p.Completed < p.Total && !lastTick.IsZero() && now.Sub(lastTick) < 250*time.Millisecond {
			return
		}
		lastTick = now
		shown = true
		pct := (p.Completed * 100) / p.Total
		fmt.Fprintf(f, "\r[reify] %s %d/%d batches (%d%%)", p.Phase, p.Completed, p.Total, pct)
	})
	finish := func() {
		mu.Lock()
		defer mu.Unlock()
		if shown {
			fmt.Fprint(f, "\r                                                      \r")
			shown = false
		}
	}
	return opt, finish
}

func scopeFor(result *reify.Result, mode reify.Mode) string {
	arch := "unknown"
	if result != nil && result.Artifact != nil {
		arch = string(result.Artifact.Target.Architecture)
	}
	if suffix := modeScopeSuffix[mode]; suffix != "" {
		return arch + "-" + suffix
	}
	return arch + "-" + modeScopeSuffix[reify.ModeAll]
}

// modeScopeSuffix names each mode once, so the scope string has one source.
var modeScopeSuffix = map[reify.Mode]string{
	reify.ModeASM:    "assembly",
	reify.ModeLowIR:  "lowir",
	reify.ModeSSAIR:  "ssair",
	reify.ModeSource: "source",
	reify.ModeAll:    "all",
}

func writeLiftText(w io.Writer, result *reify.Result, layouts *recoveredLayouts) error {
	arch := string(result.Artifact.Target.Architecture)
	switch result.Mode {
	case reify.ModeASM:
		fmt.Fprintf(w, "Scope: %s assembly\n", arch)
		fmt.Fprintf(w, "Region: address=0x%x size=%d\n", result.Region.Address, result.Region.Size)
		fmt.Fprintf(w, "Instructions: %d\n", result.Instructions)
		fmt.Fprintf(w, "Diagnostics: %d\n", len(result.Diagnostics))
		if _, err := io.WriteString(w, result.Assembly); err != nil {
			return err
		}
	case reify.ModeLowIR:
		fmt.Fprintf(w, "Scope: %s LowIR\n", arch)
		fmt.Fprintf(w, "Region: address=0x%x size=%d\n", result.Region.Address, result.Region.Size)
		fmt.Fprintf(w, "Functions: %d\n", result.Functions)
		fmt.Fprintf(w, "Blocks: %d\n", result.Blocks)
		fmt.Fprintf(w, "Instructions: %d\n", result.Instructions)
		fmt.Fprintf(w, "Values: %d\n", result.Values)
		fmt.Fprintf(w, "Diagnostics: %d\n", len(result.Diagnostics))
		reify.WriteBoundaryStats(w, result.BoundaryStats)
		if err := lowirtext.FormatTo(w, result.IR); err != nil {
			return err
		}
	case reify.ModeSSAIR, reify.ModeSource:
		if result.Mode == reify.ModeSSAIR {
			fmt.Fprintf(w, "Scope: %s SSair\n", arch)
		} else {
			fmt.Fprintf(w, "Scope: %s source (C)\n", arch)
		}
		fmt.Fprintf(w, "Region: address=0x%x size=%d\n", result.Region.Address, result.Region.Size)
		fmt.Fprintf(w, "Functions: %d\n", result.Functions)
		fmt.Fprintf(w, "Diagnostics: %d\n", len(result.Diagnostics))
		if result.Partial {
			fmt.Fprintf(w, "Status: partial\n")
		}
		reify.WriteBoundaryStats(w, result.BoundaryStats)
		body := result.Source
		if result.Mode == reify.ModeSSAIR {
			body = result.SSAIR
		}
		if _, err := io.WriteString(w, body); err != nil {
			return err
		}
	default:
		fmt.Fprintf(w, "Scope: %s all\n", arch)
		fmt.Fprintf(w, "Region: address=0x%x size=%d\n", result.Region.Address, result.Region.Size)
		fmt.Fprintf(w, "Functions: %d\n", result.Functions)
		fmt.Fprintf(w, "Diagnostics: %d\n", len(result.Diagnostics))
		reify.WriteBoundaryStats(w, result.BoundaryStats)
		fmt.Fprintf(w, "===== 1asm =====\n%s", result.Assembly)
		if result.Assembly != "" && !strings.HasSuffix(result.Assembly, "\n") {
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(w, "===== 2lowir =====\n"); err != nil {
			return err
		}
		if err := lowirtext.FormatTo(w, result.IR); err != nil {
			return err
		}
		fmt.Fprintf(w, "===== 3ssair =====\n%s", result.SSAIR)
		fmt.Fprintf(w, "===== 4source =====\n%s", result.Source)
	}
	if layouts != nil && len(layouts.Structs) > 0 {
		if result.Mode == reify.ModeAll {
			fmt.Fprintf(w, "===== 5structures =====\n")
		} else {
			fmt.Fprintln(w, "Structures:")
		}
		if err := writeStructTable(w, layouts.Structs); err != nil {
			return err
		}
	}
	reify.WriteLanguage(w, result.Artifact.Language)
	for _, diagnostic := range result.Diagnostics {
		fmt.Fprintf(w, "Note [%s]: %s\n", diagnostic.Code, diagnostic.Message)
	}
	return nil
}

// callsReport is the JSON body of the calls command. Edges is always a list, so
// a function without calls serializes as [] rather than null.
type configReport struct {
	Scope   string             `json:"scope"`
	File    string             `json:"file"`
	Sources []reify.ConfigPath `json:"sources"`
	Note    string             `json:"note"`
}

// config prints the configuration stack. Rank orders the first code reference,
// which is what the binary shows; Env names the override the same function
// reads, and that is the precedence evidence the report carries.
func (e *commandEnv) config(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("config requires exactly one file", 2)
	}
	var options []reify.Option
	if c.IsSet("format") {
		options = append(options, reify.WithFormat(c.String("format")))
	}
	artifact, _, err := reify.Inspect(e.ctx, c.Args().First(), options...)
	if err != nil {
		return cli.NewExitError(err, 1)
	}
	defer func() { _ = artifact.Close() }()
	sources, err := reify.ConfigPaths(e.ctx, artifact)
	if err != nil {
		return cli.NewExitError(err, 1)
	}
	if sources == nil {
		sources = []reify.ConfigPath{}
	}
	note := "Rank is the first code reference; Env names the override the same function reads."
	if c.Bool("json") {
		return writeJSON(e.stdout, configReport{
			Scope: "config", File: artifact.Origin.Name, Sources: sources, Note: note,
		})
	}
	var text bytes.Buffer
	fmt.Fprintf(&text, "Scope: %s configuration sources\n", artifact.Target.Architecture)
	fmt.Fprintf(&text, "Sources: %d\n", len(sources))
	w := tabwriter.NewWriter(&text, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "RANK\tSCOPE\tPATH\tENV\tFUNCTION\tREFS")
	for _, source := range sources {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%d\n", source.Rank, source.Scope, source.Path,
			strings.Join(source.Env, ","), functionLabel(source.Function, source.FunctionName), source.References)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(&text, "Note: %s\n", note)
	_, err = e.stdout.Write(text.Bytes())
	return err
}

type formatsReport struct {
	Scope string             `json:"scope"`
	File  string             `json:"file"`
	Func  string             `json:"func,omitempty"`
	Calls []reify.FormatCall `json:"calls"`
}

// formats resolves the printf-family calls. BuiltCommand carries the string a
// buffer-writing call produces, which is what a command-construction review
// needs.
func (e *commandEnv) formats(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("formats requires exactly one file", 2)
	}
	var options []reify.Option
	if c.IsSet("format") {
		options = append(options, reify.WithFormat(c.String("format")))
	}
	artifact, _, err := reify.Inspect(e.ctx, c.Args().First(), options...)
	if err != nil {
		return cli.NewExitError(err, 1)
	}
	defer func() { _ = artifact.Close() }()
	var names []string
	if name := c.String("func"); name != "" {
		names = append(names, name)
	}
	calls, err := reify.FormatCalls(e.ctx, artifact, names...)
	if err != nil {
		return cli.NewExitError(err, 1)
	}
	if calls == nil {
		calls = []reify.FormatCall{}
	}
	if c.Bool("json") {
		return writeJSON(e.stdout, formatsReport{
			Scope: "formats", File: artifact.Origin.Name, Func: c.String("func"), Calls: calls,
		})
	}
	var text bytes.Buffer
	fmt.Fprintf(&text, "Scope: %s format calls\n", artifact.Target.Architecture)
	fmt.Fprintf(&text, "Calls: %d\n", len(calls))
	w := tabwriter.NewWriter(&text, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "SITE\tFUNCTION\tCALLEE\tFORMAT\tEXPANSION")
	for _, call := range calls {
		fmt.Fprintf(w, "0x%x\t%s\t%s\t%s\t%s\n", call.Site,
			functionLabel(call.Function, call.FunctionName), call.CalleeName,
			strconv.Quote(call.Format), call.Expansion)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	_, err = e.stdout.Write(text.Bytes())
	return err
}

type tablesReport struct {
	Scope  string            `json:"scope"`
	File   string            `json:"file"`
	Func   string            `json:"func,omitempty"`
	Tables []reify.JumpTable `json:"tables"`
}

// tables recovers the switch dispatch tables. Without --func the whole image is
// scanned, which is the "find the table base" mode; with --func only that
// function is decoded.
func (e *commandEnv) tables(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("tables requires exactly one file", 2)
	}
	var options []reify.Option
	if c.IsSet("format") {
		options = append(options, reify.WithFormat(c.String("format")))
	}
	artifact, _, err := reify.Inspect(e.ctx, c.Args().First(), options...)
	if err != nil {
		return cli.NewExitError(err, 1)
	}
	defer func() { _ = artifact.Close() }()
	var names []string
	if name := c.String("func"); name != "" {
		names = append(names, name)
	}
	tables, err := reify.JumpTables(e.ctx, artifact, names...)
	if err != nil {
		return cli.NewExitError(err, 1)
	}
	if tables == nil {
		tables = []reify.JumpTable{}
	}
	if c.Bool("json") {
		return writeJSON(e.stdout, tablesReport{
			Scope: "tables", File: artifact.Origin.Name, Func: c.String("func"), Tables: tables,
		})
	}
	var text bytes.Buffer
	fmt.Fprintf(&text, "Scope: %s dispatch tables"+"\n", artifact.Target.Architecture)
	fmt.Fprintf(&text, "Tables: %d\n", len(tables))
	w := tabwriter.NewWriter(&text, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "SITE\tFUNCTION\tBASE\tENTRY\tFORM\tTARGETS")
	for _, table := range tables {
		form := "absolute"
		if table.Relative {
			form = "relative"
		}
		targets := make([]string, 0, len(table.Entries))
		for _, target := range table.Entries {
			targets = append(targets, fmt.Sprintf("0x%x", target))
		}
		fmt.Fprintf(w, "0x%x\t%s\t0x%x\t%d\t%s\t%s\n", table.Site,
			functionLabel(table.Function, table.FunctionName), table.Base, table.EntrySize, form,
			strings.Join(targets, " "))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	_, err = e.stdout.Write(text.Bytes())
	return err
}

type callsReport struct {
	Scope    string                   `json:"scope"`
	File     string                   `json:"file"`
	Focus    string                   `json:"focus,omitempty"`
	Address  uint64                   `json:"address,omitempty"`
	Depth    int                      `json:"depth,omitempty"`
	Reverse  bool                     `json:"reverse,omitempty"`
	Edges    []reify.CallEdge         `json:"edges"`
	Coverage *reify.CallGraphCoverage `json:"coverage"`
}

func (e *commandEnv) calls(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("calls requires exactly one file", 2)
	}
	focus := strings.TrimSpace(c.String("func"))
	if address := strings.TrimSpace(c.String("addr")); address != "" {
		if focus != "" {
			return cli.NewExitError("calls accepts --func or --addr, not both", 2)
		}
		focus = address
	}
	all := c.Bool("all")
	if all && focus != "" {
		return cli.NewExitError("calls accepts --all or a focus, not both", 2)
	}
	if !all && focus == "" {
		return cli.NewExitError("calls requires --func, --addr or --all", 2)
	}
	depth := c.Int("depth")
	if depth < 0 {
		return cli.NewExitError("calls: --depth must not be negative", 2)
	}
	if !c.IsSet("depth") {
		// Direct calls are the answer a caller expects; --depth 0 asks for
		// every reachable hop explicitly.
		depth = 1
	}
	var options []reify.Option
	if c.IsSet("format") {
		options = append(options, reify.WithFormat(c.String("format")))
	}
	artifact, _, err := reify.Inspect(e.ctx, c.Args().First(), options...)
	if err != nil {
		return cli.NewExitError(err, 1)
	}
	defer func() { _ = artifact.Close() }()
	detailed, err := reify.CallGraphDetailed(e.ctx, artifact, reify.CallGraphOptions{
		Focus: focus, Depth: depth, All: all, Reverse: c.Bool("reverse"),
	})
	if err != nil {
		return cli.NewExitError(err, 1)
	}
	edges := detailed.Edges
	if edges == nil {
		edges = []reify.CallEdge{}
	}
	coverage := detailed.Coverage
	report := callsReport{
		Scope: "calls", File: artifact.Origin.Name, Focus: focus, Depth: depth,
		Reverse: c.Bool("reverse"), Edges: edges, Coverage: &coverage,
	}
	if len(edges) > 0 {
		report.Address = edges[0].Caller
		if c.Bool("reverse") {
			report.Address = edges[0].Callee
		}
	}
	if c.Bool("json") {
		return writeJSON(e.stdout, report)
	}
	var text bytes.Buffer
	fmt.Fprintf(&text, "Scope: %s calls (%s)\n", artifact.Target.Architecture, directionName(c.Bool("reverse")))
	if all {
		fmt.Fprintln(&text, "Focus: every function")
	} else {
		fmt.Fprintf(&text, "Focus: %s\nDepth: %d\n", focus, depth)
	}
	fmt.Fprintf(&text, "Edges: %d\n", len(edges))
	fmt.Fprintf(&text, "Coverage: functions=%d refs=%d truncated=%t\n", coverage.Functions, coverage.Refs, coverage.Truncated)
	if len(edges) == 0 && coverage.Truncated {
		fmt.Fprintln(&text, "Note: the reference scan was truncated; this empty result is not proof of no calls.")
	}
	w := tabwriter.NewWriter(&text, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "SITE\tCALLER\tCALLEE\tINSTRUCTION")
	for _, edge := range edges {
		fmt.Fprintf(w, "0x%x\t%s\t%s\t%s\n", edge.Site, functionLabel(edge.Caller, edge.CallerName), functionLabel(edge.Callee, edge.CalleeName), edge.Instruction)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	_, err = e.stdout.Write(text.Bytes())
	return err
}

func directionName(reverse bool) string {
	if reverse {
		return "callers"
	}
	return "callees"
}

func functionLabel(address uint64, name string) string {
	if name == "" {
		return fmt.Sprintf("sub_0x%x", address)
	}
	return name
}

// dynamicReport inlines the metadata report so its fields stay at the top
// level, next to the scope marker every command emits.
type dynamicReport struct {
	Scope string `json:"scope"`
	reify.DynamicInfo
}

func (e *commandEnv) dynamic(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("dynamic requires exactly one file", 2)
	}
	if c.Bool("unreachable") && !c.Bool("reachability") {
		return cli.NewExitError("dynamic: --unreachable requires --reachability", 2)
	}
	var options []reify.Option
	if c.IsSet("format") {
		options = append(options, reify.WithFormat(c.String("format")))
	}
	artifact, _, err := reify.Inspect(e.ctx, c.Args().First(), options...)
	if err != nil {
		return cli.NewExitError(err, 1)
	}
	defer func() { _ = artifact.Close() }()
	info := reify.DynamicFromArtifact(artifact)
	if !c.Bool("reachability") {
		if c.Bool("json") {
			return writeJSON(e.stdout, dynamicReport{Scope: "dynamic", DynamicInfo: info})
		}
		fmt.Fprintf(e.stdout, "Scope: dynamic (%s)\n", artifact.Target.Architecture)
		fmt.Fprintf(e.stdout, "Libraries: %d\n", len(info.Libraries))
		for _, library := range info.Libraries {
			fmt.Fprintf(e.stdout, "  %s\n", library)
		}
		fmt.Fprintf(e.stdout, "Symbols: %d\n", len(info.Symbols))
		return nil
	}
	entries, err := reify.DynamicReachability(e.ctx, artifact)
	if err != nil {
		return cli.NewExitError(err, 1)
	}
	if c.Bool("unreachable") {
		filtered := make([]reify.ImportReachability, 0, len(entries))
		for _, entry := range entries {
			if !entry.Reachable {
				filtered = append(filtered, entry)
			}
		}
		entries = filtered
	}
	option := "all"
	if c.Bool("unreachable") {
		option = "unreachable"
	}
	if c.Bool("json") {
		return writeJSON(e.stdout, struct {
			Scope   string                     `json:"scope"`
			Option  string                     `json:"option"`
			Imports []reify.ImportReachability `json:"imports"`
		}{Scope: "dynamic", Option: option, Imports: entries})
	}
	fmt.Fprintf(e.stdout, "Scope: dynamic reachability (%s) option=%s\n", artifact.Target.Architecture, option)
	fmt.Fprintf(e.stdout, "Imports: %d\n", len(entries))
	w := tabwriter.NewWriter(e.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "REACHABLE\tNAME\tPLT\tCALLER\tSITES")
	for _, entry := range entries {
		fmt.Fprintf(w, "%t\t%s\t0x%x\t%s\t%d\n", entry.Reachable, entry.Name, entry.PLT, functionLabel(entry.Caller, entry.CallerName), entry.CallSites)
	}
	return w.Flush()
}
