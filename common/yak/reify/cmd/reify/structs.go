package main

import (
	"bytes"
	"fmt"
	"text/tabwriter"

	cli "github.com/yaklang/yaklang/common/urfavecli"
	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
)

type structsReport struct {
	Scope   string                  `json:"scope"`
	Program string                  `json:"program,omitempty"`
	Structs []*structrecover.Struct `json:"structs"`
	CSource string                  `json:"c_source,omitempty"`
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
		options = append(options, reify.WithFunction(function))
	}
	result, err := reify.Lift(e.ctx, path, options...)
	if err != nil {
		return err
	}
	defer func() { _ = result.Close() }()
	if result.Program == nil {
		return cli.NewExitError("structs: lift produced no SSA program", 1)
	}
	structs, err := structrecover.Recover(result.Program, structrecover.WithMinFields(c.Int("min-fields")))
	if err != nil {
		return err
	}
	if err := (structrecover.HeuristicNamer{}).Name(e.ctx, structs); err != nil {
		return err
	}
	report := structsReport{Scope: "structs", Program: result.ProgramName, Structs: structs}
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
