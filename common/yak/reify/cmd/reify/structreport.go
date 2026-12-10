package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// recoveredLayouts is the structure part of one lift. The table, the JSON
// fields and the C declarations all read the same slices.
type recoveredLayouts struct {
	Structs     []*structrecover.Struct    `json:"structs,omitempty"`
	Stack       []*structrecover.StackVar  `json:"stack,omitempty"`
	Partial     bool                       `json:"partial,omitempty"`
	Diagnostics []structrecover.Diagnostic `json:"diagnostics,omitempty"`
}

// recoverLiftLayouts derives aggregate layouts from the memory facts of a
// lifted program. Absolute stores resolve through the image symbols, so two
// functions that write one global share an object.
func recoverLiftLayouts(ctx context.Context, result *reify.Result, language string, minFields int) (*recoveredLayouts, error) {
	if result == nil || result.Program == nil {
		return nil, fmt.Errorf("structure recovery needs an SSA program")
	}
	if language == "" && result.Artifact != nil && result.Artifact.Language != nil {
		language = string(result.Artifact.Language.Language)
	}
	switch language {
	case "go":
		language = "golang"
	case "c++":
		language = "cpp"
	}
	options := []structrecover.Option{
		structrecover.WithMinFields(minFields),
		structrecover.WithLanguage(language),
		structrecover.WithContext(ctx),
		structrecover.WithBudget(structrecover.Budget{
			MaxObjects: 8192,
			MaxOps:     500000,
			MaxDepth:   32,
		}),
	}
	if result.Artifact != nil && result.Artifact.Image != nil {
		image := result.Artifact.Image
		options = append(options, structrecover.WithAddressBase(func(address uint64) (uint64, uint64, bool) {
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
		options = append(options, structrecover.WithRelocationHints(hints))
		typeInfo := structrecover.TypeInfoScopes(result.Artifact)
		options = append(options, structrecover.WithClassBases(func(class string) []structrecover.ClassBase {
			if bases := structrecover.ClassBases(result.Artifact, class); len(bases) > 0 {
				return bases
			}
			// RTTI is authoritative: a class with typeinfo keeps exactly the
			// bases the typeinfo names, and a leaf keeps none.
			if typeInfo[class] {
				return nil
			}
			return structrecover.ClassBasesFromIR(result.IR, class)
		}))
		options = append(options, structrecover.WithHasTypeInfo(func(class string) bool {
			return typeInfo[class]
		}))
		options = append(options, structrecover.WithVTableInfo(func(class string) structrecover.VTableInfo {
			return structrecover.VTableInfoOf(result.Artifact, class)
		}))
		knownClasses := symbol.KnownClassScopes(image.Symbols)
		options = append(options, structrecover.WithKnownClass(func(scope string) bool {
			return knownClasses[scope]
		}))
	}
	recovered, err := structrecover.RecoverDetailed(result.Program, options...)
	if err != nil {
		return nil, err
	}
	if err := (structrecover.HeuristicNamer{}).Name(ctx, recovered.Structs); err != nil {
		return nil, err
	}
	return &recoveredLayouts{
		Structs:     recovered.Structs,
		Stack:       recovered.Stack,
		Partial:     recovered.Partial,
		Diagnostics: recovered.Diagnostics,
	}, nil
}

// renderLayouts returns the recovered C declarations. An empty result means
// the program produced no aggregate.
func renderLayouts(layouts *recoveredLayouts) string {
	if layouts == nil || len(layouts.Structs) == 0 {
		return ""
	}
	return structrecover.RenderC(layouts.Structs)
}

// writeStructTable prints the recovered layouts as a table. The columns match
// the old diagnostic command so scripts keep working.
func writeStructTable(w io.Writer, layouts []*structrecover.Struct) error {
	var text bytes.Buffer
	tw := tabwriter.NewWriter(&text, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "STRUCT\tSIZE\tFIELDS\tMEMBERS\tHITS\tCONFIDENCE")
	for _, candidate := range layouts {
		shape := ""
		for index, field := range candidate.Fields {
			if index > 0 {
				shape += ","
			}
			kind := field.Kind.String()
			if field.Unsigned && (field.Kind == structrecover.KindInt || field.Kind == structrecover.KindUInt) {
				kind = "uint"
			}
			shape += fmt.Sprintf("%d:%s(%d)", field.Offset, kind, field.Size)
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\t%d\t%d\t%.2f\n", candidate.Name, candidate.Size, shape, len(candidate.Members), candidate.Hits, candidate.Confidence)
	}
	_ = tw.Flush()
	_, err := io.Copy(w, &text)
	return err
}
