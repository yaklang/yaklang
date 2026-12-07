package main

import (
	"bytes"
	"fmt"
	"text/tabwriter"

	cli "github.com/yaklang/yaklang/common/urfavecli"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

type structsReport struct {
	Scope   string                    `json:"scope"`
	Program string                    `json:"program,omitempty"`
	Structs []*structrecover.Struct   `json:"structs"`
	Stack   []*structrecover.StackVar `json:"stack,omitempty"`
	CSource string                    `json:"c_source,omitempty"`
}

func (e *commandEnv) structs(c *cli.Context) error {
	if c.NArg() != 1 {
		return cli.NewExitError("structs requires exactly one file", 2)
	}
	path := c.Args().First()
	options := []reify.Option{
		reify.WithMode(reify.ModeSSAIR),
		reify.WithProgramName("structs"),
	}
	if function := c.String("func"); function != "" {
		options = append(options, reify.WithFunction(function), reify.WithCallees(true))
	}
	result, err := reify.Lift(e.ctx, path, options...)
	if err != nil {
		return err
	}
	defer func() { _ = result.Close() }()
	if result.Program == nil {
		return cli.NewExitError("structs: lift produced no SSA program", 1)
	}
	language := c.String("language")
	if language == "" && result.Artifact != nil && result.Artifact.Language != nil {
		language = string(result.Artifact.Language.Language)
	}
	switch language {
	case "go":
		language = "golang"
	case "c++":
		language = "cpp"
	}
	recoverOptions := []structrecover.Option{
		structrecover.WithMinFields(c.Int("min-fields")),
		structrecover.WithLanguage(language),
	}
	if result.Artifact != nil && result.Artifact.Image != nil {
		image := result.Artifact.Image
		recoverOptions = append(recoverOptions, structrecover.WithAddressBase(func(address uint64) (uint64, uint64, bool) {
			entry, ok := image.SymbolAt(address)
			if !ok || entry.Imported || entry.Address == 0 || entry.Kind != symbol.SymbolObject {
				return 0, 0, false
			}
			return entry.Address, entry.Size, true
		}))
		hints := make([]structrecover.RelocationHint, 0, len(image.Relocations))
		for _, relocation := range image.Relocations {
			hints = append(hints, structrecover.RelocationHint{Address: relocation.Address, Value: relocation.Value})
		}
		if result.Artifact.Hints != nil {
			for slot, target := range result.Artifact.Hints.GOTRelocs {
				hints = append(hints, structrecover.RelocationHint{Address: slot, Value: target})
			}
		}
		recoverOptions = append(recoverOptions, structrecover.WithRelocationHints(hints))
	}
	recovered, err := structrecover.RecoverDetailed(result.Program, recoverOptions...)
	if err != nil {
		return err
	}
	structs := recovered.Structs
	if err := (structrecover.HeuristicNamer{}).Name(e.ctx, structs); err != nil {
		return err
	}
	report := structsReport{Scope: "structs", Program: result.ProgramName, Structs: structs, Stack: recovered.Stack}
	if c.Bool("json") {
		report.CSource = structrecover.RenderC(structs)
		return writeJSON(e.stdout, report)
	}
	if c.Bool("c") {
		_, err := fmt.Fprint(e.stdout, structrecover.RenderC(structs))
		return err
	}
	var text bytes.Buffer
	w := tabwriter.NewWriter(&text, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "STRUCT\tSIZE\tFIELDS\tMEMBERS\tHITS\tCONFIDENCE")
	for _, candidate := range structs {
		shape := ""
		for index, field := range candidate.Fields {
			if index > 0 {
				shape += ","
			}
			shape += fmt.Sprintf("%d:%s(%d)", field.Offset, field.Kind, field.Size)
		}
		fmt.Fprintf(w, "%s\t%d\t%s\t%d\t%d\t%.2f\n", candidate.Name, candidate.Size, shape, len(candidate.Members), candidate.Hits, candidate.Confidence)
	}
	_ = w.Flush()
	_, err = e.stdout.Write(text.Bytes())
	return err
}
