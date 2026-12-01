package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	cli "github.com/yaklang/yaklang/common/urfavecli"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/clr"
	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// managedReport is the JSON shape of a metadata query. The method table is not
// included unless a filter names methods, because a large assembly has tens of
// thousands of rows.
type managedReport struct {
	Scope       string                    `json:"scope"`
	Input       string                    `json:"input"`
	Summary     core.ManagedSummary       `json:"summary"`
	Assembly    *core.ManagedAssembly     `json:"assembly,omitempty"`
	Module      string                    `json:"module,omitempty"`
	Streams     []core.ManagedStream      `json:"streams,omitempty"`
	References  []core.ManagedAssemblyRef `json:"references,omitempty"`
	EntryPoint  string                    `json:"entry_point,omitempty"`
	Types       []core.ManagedType        `json:"types,omitempty"`
	Methods     []core.ManagedMethod      `json:"methods,omitempty"`
	Diagnostics []core.Diagnostic         `json:"diagnostics,omitempty"`
	Count       int                       `json:"count,omitempty"`
	HardErrors  int                       `json:"hard_errors,omitempty"`
}

func (e *commandEnv) managed(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("managed requires exactly one file", 2)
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
	if artifact.Managed == nil {
		return cli.NewExitError("managed: input has no CLI metadata", 2)
	}
	image := artifact.Managed
	limit := c.Int("limit")
	mode := c.String("mode")
	if mode == "" {
		switch {
		case c.Bool("check"):
			mode = "check"
		case c.Bool("types"):
			mode = "types"
		case c.Bool("methods"):
			mode = "methods"
		case c.String("type") != "":
			mode = "type"
		case c.String("method") != "":
			mode = "method"
		default:
			mode = "summary"
		}
	}
	switch mode {
	case "summary":
		return e.managedSummary(artifact, c.Bool("json"))
	case "types":
		return e.managedTypes(image, c.Bool("json"), limit)
	case "methods":
		return e.managedMethods(image, c.Bool("json"), limit)
	case "type":
		return e.managedType(image, c.String("type"), c.Bool("json"), limit)
	case "method":
		return e.managedMethod(e.ctx, artifact, c.String("method"), c.Bool("json"), limit)
	case "check":
		return e.managedCheck(artifact, c.Bool("json"))
	default:
		return cli.NewExitError(fmt.Sprintf("managed: unknown mode %q", mode), 2)
	}
}

func (e *commandEnv) managedSummary(artifact *core.Artifact, asJSON bool) error {
	image := artifact.Managed
	if asJSON {
		return writeJSON(e.stdout, managedReport{
			Scope: "managed CLI metadata", Input: artifact.Origin.Name, Summary: image.Summary(),
			Assembly: image.Assembly, Module: image.ModuleName, Streams: image.Streams,
			References: image.References, EntryPoint: image.EntryPoint,
		})
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Scope: managed CLI metadata\n")
	fmt.Fprintf(&text, "Input: %q\n", artifact.Origin.Name)
	fmt.Fprintf(&text, "Size: %d bytes\n", artifact.Origin.Size)
	fmt.Fprintf(&text, "Loader: %s\n", artifact.Loader.Name())
	fmt.Fprintf(&text, "Kind: %s\n", artifact.Kind)
	reify.WriteManaged(&text, image)
	if len(image.HeaderFlags) > 0 {
		fmt.Fprintf(&text, "CLI flags: %s\n", strings.Join(image.HeaderFlags, " "))
	}
	if len(image.Streams) > 0 {
		fmt.Fprintf(&text, "Streams: ")
		for index, stream := range image.Streams {
			if index > 0 {
				text.WriteString(", ")
			}
			fmt.Fprintf(&text, "%s 0x%x+%d", stream.Name, stream.Offset, stream.Size)
		}
		text.WriteString("\n")
	}
	if len(image.References) > 0 {
		fmt.Fprintf(&text, "References: %d\n", len(image.References))
	}
	_, err := io.WriteString(e.stdout, text.String())
	return err
}

func (e *commandEnv) managedTypes(image *core.ManagedImage, asJSON bool, limit int) error {
	types := image.Types
	if limit > 0 && len(types) > limit {
		types = types[:limit]
	}
	if asJSON {
		return writeJSON(e.stdout, managedReport{Scope: "managed types", Summary: image.Summary(), Types: types, Count: len(types)})
	}
	w := tabwriter.NewWriter(e.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "TOKEN\tFLAGS\tNAME\tBASE\tMETHODS")
	for _, typ := range types {
		fmt.Fprintf(w, "0x%08x\t%s\t%s\t%s\t%d\n", typ.Token, strings.Join(typ.Attributes, " "), typ.FullName, typ.BaseType, len(typ.Methods))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if limit > 0 && len(image.Types) > limit {
		fmt.Fprintf(e.stdout, "... %d more types (--limit 0 lists all)\n", len(image.Types)-limit)
	}
	return nil
}

func (e *commandEnv) managedMethods(image *core.ManagedImage, asJSON bool, limit int) error {
	methods := image.Methods
	if limit > 0 && len(methods) > limit {
		methods = methods[:limit]
	}
	if asJSON {
		return writeJSON(e.stdout, managedReport{Scope: "managed methods", Summary: image.Summary(), Methods: methods, Count: len(methods)})
	}
	w := tabwriter.NewWriter(e.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "TOKEN\tRVA\tNAME\tSIGNATURE")
	for _, method := range methods {
		fmt.Fprintf(w, "0x%08x\t0x%x\t%s\t%s\n", method.Token, method.RVA, method.Name, method.Signature)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if limit > 0 && len(image.Methods) > limit {
		fmt.Fprintf(e.stdout, "... %d more methods (--limit 0 lists all)\n", len(image.Methods)-limit)
	}
	return nil
}

func (e *commandEnv) managedType(image *core.ManagedImage, name string, asJSON bool, limit int) error {
	typ := image.TypeByFullName(name)
	if typ == nil {
		return cli.NewExitError(fmt.Sprintf("managed: type %q does not exist", name), 2)
	}
	methods := image.MethodsOfType(typ.FullName)
	if limit > 0 && len(methods) > limit {
		methods = methods[:limit]
	}
	if asJSON {
		return writeJSON(e.stdout, managedReport{Scope: "managed type", Summary: image.Summary(), Types: []core.ManagedType{*typ}, Methods: managedMethodValues(methods), Count: len(methods)})
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Type: %s\nToken: 0x%08x\n", typ.FullName, typ.Token)
	if len(typ.Attributes) > 0 {
		fmt.Fprintf(&text, "Attributes: %s\n", strings.Join(typ.Attributes, " "))
	}
	if typ.BaseType != "" {
		fmt.Fprintf(&text, "Base: %s\n", typ.BaseType)
	}
	if typ.EnclosingType != "" {
		fmt.Fprintf(&text, "Enclosing: %s\n", typ.EnclosingType)
	}
	if len(typ.Interfaces) > 0 {
		fmt.Fprintf(&text, "Interfaces: %s\n", strings.Join(typ.Interfaces, ", "))
	}
	if len(typ.Fields) > 0 {
		fmt.Fprintln(&text, "Fields:")
		for _, field := range typ.Fields {
			fmt.Fprintf(&text, "  0x%08x %s %s", field.Token, field.Type, field.Name)
			if len(field.Attributes) > 0 {
				fmt.Fprintf(&text, " [%s]", strings.Join(field.Attributes, " "))
			}
			text.WriteString("\n")
		}
	}
	fmt.Fprintf(&text, "Methods: %d\n", len(typ.Methods))
	for _, method := range methods {
		fmt.Fprintf(&text, "  0x%08x rva=0x%x %s\n", method.Token, method.RVA, method.Signature)
	}
	_, err := io.WriteString(e.stdout, text.String())
	return err
}

func (e *commandEnv) managedMethod(ctx context.Context, artifact *core.Artifact, selector string, asJSON bool, limit int) error {
	methods := findManagedMethods(artifact.Managed, selector)
	if len(methods) == 0 {
		return cli.NewExitError(fmt.Sprintf("managed: method %q does not exist", selector), 2)
	}
	if limit > 0 && len(methods) > limit {
		methods = methods[:limit]
	}
	session, err := clr.NewSession(artifact)
	if err != nil {
		return err
	}
	var diagnostics []core.Diagnostic
	for _, method := range methods {
		body, methodDiagnostics, err := session.DecodeMethod(method)
		diagnostics = append(diagnostics, methodDiagnostics...)
		if err != nil {
			diagnostics = append(diagnostics, core.Diagnostic{Code: "il-decode-error",
				Message: fmt.Sprintf("method 0x%08x %s: %v", method.Token, method.Name, err)})
			continue
		}
		method.Body = body
	}
	if asJSON {
		return writeJSON(e.stdout, managedReport{Scope: "managed methods", Summary: artifact.Managed.Summary(), Methods: managedMethodValues(methods), Diagnostics: diagnostics, Count: len(methods)})
	}
	for index, method := range methods {
		if index > 0 {
			fmt.Fprintln(e.stdout)
		}
		if method.Body == nil {
			fmt.Fprintf(e.stdout, "Method 0x%08x %s: no decoded body\n", method.Token, method.Signature)
			continue
		}
		_, err := io.WriteString(e.stdout, clr.FormatBody(method, method.Body))
		if err != nil {
			return err
		}
	}
	for _, diagnostic := range diagnostics {
		fmt.Fprintf(e.stdout, "Note [%s]: %s\n", diagnostic.Code, diagnostic.Message)
	}
	return nil
}

func (e *commandEnv) managedCheck(artifact *core.Artifact, asJSON bool) error {
	session, err := clr.NewSession(artifact)
	if err != nil {
		return err
	}
	count, diagnostics, err := session.DecodeAll()
	if err != nil {
		return err
	}
	hard := 0
	for _, diagnostic := range diagnostics {
		if isHardManagedDiagnostic(diagnostic.Code) {
			hard++
		}
	}
	if asJSON {
		report := managedReport{Scope: "managed structural check", Summary: artifact.Managed.Summary(),
			Diagnostics: diagnostics, Count: count, HardErrors: hard}
		if err := writeJSON(e.stdout, report); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(e.stdout, "Scope: managed structural check\n")
		fmt.Fprintf(e.stdout, "Input: %q\n", artifact.Origin.Name)
		reify.WriteManaged(e.stdout, artifact.Managed)
		fmt.Fprintf(e.stdout, "Decoded IL methods: %d\n", count)
		fmt.Fprintf(e.stdout, "Diagnostics: %d (hard %d)\n", len(diagnostics), hard)
		shown := 0
		for _, diagnostic := range diagnostics {
			if !isHardManagedDiagnostic(diagnostic.Code) && shown >= 20 {
				continue
			}
			fmt.Fprintf(e.stdout, "Note [%s]: %s\n", diagnostic.Code, diagnostic.Message)
			shown++
			if shown >= 200 {
				fmt.Fprintf(e.stdout, "... %d more diagnostics\n", len(diagnostics)-shown)
				break
			}
		}
	}
	if hard > 0 {
		return cli.NewExitError(fmt.Sprintf("managed: %d hard structural errors", hard), 1)
	}
	return nil
}

func managedMethodValues(methods []*core.ManagedMethod) []core.ManagedMethod {
	values := make([]core.ManagedMethod, 0, len(methods))
	for _, method := range methods {
		if method != nil {
			values = append(values, *method)
		}
	}
	return values
}

// findManagedMethods accepts a metadata token or a simple/full name.
func findManagedMethods(image *core.ManagedImage, selector string) []*core.ManagedMethod {
	if strings.HasPrefix(selector, "0x") || strings.HasPrefix(selector, "0X") {
		if value, err := strconv.ParseUint(selector[2:], 16, 32); err == nil {
			if method := image.MethodByToken(uint32(value)); method != nil {
				return []*core.ManagedMethod{method}
			}
		}
	}
	methods := image.MethodByName(selector)
	sort.SliceStable(methods, func(i, j int) bool { return methods[i].Token < methods[j].Token })
	return methods
}

// isHardManagedDiagnostic reports a structural error. Signature and table gaps
// are hard: they mean a query would return a wrong name or a missing method.
func isHardManagedDiagnostic(code string) bool {
	switch code {
	case "il-unknown-opcode", "il-truncated", "il-branch-target", "il-decode-error",
		"il-local-signature", "il-eh-section", "il-token-error", "il-block-end",
		"clr-signature-error", "clr-method-list", "clr-field-list", "clr-nested-cycle":
		return true
	}
	return false
}
