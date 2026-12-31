package reify

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// FormatArgument is one value a call passes for one format directive.
type FormatArgument struct {
	Index     int    `json:"index"`
	Directive string `json:"directive,omitempty"`
	Value     uint64 `json:"value,omitempty"`
	Text      string `json:"text,omitempty"`
	Resolved  bool   `json:"resolved"`
}

// FormatCall is one printf-family call with its format string and the values
// the caller passes. Expansion is the format with every resolved argument
// substituted; BuiltCommand is set only for the calls that write into a buffer,
// such as snprintf, where the expansion is the string the call produces.
type FormatCall struct {
	Site          uint64           `json:"site"`
	Function      uint64           `json:"function"`
	FunctionName  string           `json:"function_name,omitempty"`
	Callee        uint64           `json:"callee"`
	CalleeName    string           `json:"callee_name,omitempty"`
	Format        string           `json:"format,omitempty"`
	FormatAddress uint64           `json:"format_address,omitempty"`
	Arguments     []FormatArgument `json:"arguments,omitempty"`
	Expansion     string           `json:"format_expansion,omitempty"`
	BuiltCommand  string           `json:"built_command,omitempty"`
}

// formatSignature locates the format string in the argument list. Argument
// counts from the left in the C prototype, which is also the ABI order.
type formatSignature struct {
	Argument int
	Builds   bool
}

// formatSignatures lists only functions whose prototype a library ABI fixes.
// A project's own error()/warn() wrapper has an unknown prototype, so it is not
// listed; guessing an index there would read the wrong register.
var formatSignatures = map[string]formatSignature{
	"printf":         {Argument: 0},
	"__printf_chk":   {Argument: 1},
	"vprintf":        {Argument: 0},
	"sprintf":        {Argument: 1, Builds: true},
	"snprintf":       {Argument: 2, Builds: true},
	"__sprintf_chk":  {Argument: 3, Builds: true},
	"__snprintf_chk": {Argument: 4, Builds: true},
	"vsprintf":       {Argument: 1, Builds: true},
	"vsnprintf":      {Argument: 2, Builds: true},
	"asprintf":       {Argument: 1, Builds: true},
	"vasprintf":      {Argument: 1, Builds: true},
	"fprintf":        {Argument: 1},
	"__fprintf_chk":  {Argument: 2},
	"vfprintf":       {Argument: 1},
	"dprintf":        {Argument: 1},
	"syslog":         {Argument: 1},
	"g_printerr":     {Argument: 0},
	"g_set_error":    {Argument: 3},
	"g_log":          {Argument: 2},
}

// FormatCalls resolves the printf-family calls of the named functions, or of
// every discovered function when no name is given. A call whose format string
// is not a constant is skipped: its argument layout is unknown.
func FormatCalls(ctx context.Context, artifact *core.Artifact, names ...string) ([]FormatCall, error) {
	if artifact == nil {
		return nil, fmt.Errorf("format calls: nil artifact")
	}
	if artifact.Parser == nil {
		return nil, fmt.Errorf("format calls: %w", core.ErrNoParser)
	}
	arguments := argumentRegisters(artifact)
	if len(arguments) == 0 {
		return nil, nil
	}
	functions, registers, err := lowIRFunctions(ctx, artifact, names)
	if err != nil {
		return nil, err
	}
	var calls []FormatCall
	for _, function := range functions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		calls = append(calls, functionFormatCalls(artifact, registers, function, arguments)...)
	}
	sort.SliceStable(calls, func(i, j int) bool { return calls[i].Site < calls[j].Site })
	return calls, nil
}

// argumentRegisters reads the integer argument registers from the architecture
// facts the parser declares; a caller never switches on the architecture.
func argumentRegisters(artifact *core.Artifact) []string {
	provider, ok := artifact.Parser.(core.ArchFactsProvider)
	if !ok {
		return nil
	}
	return provider.Facts().Registers.Arguments
}

func functionFormatCalls(artifact *core.Artifact, registers core.RegisterModel, function core.Function, arguments []string) []FormatCall {
	index := indexLowIRWithArtifact(artifact, registers, function)
	var calls []FormatCall
	for _, block := range function.Blocks {
		for position, instruction := range block.Instructions {
			if instruction.Kind != core.OpCall || len(instruction.Operands) == 0 {
				continue
			}
			target, name, ok := directCallTarget(artifact, instruction)
			if !ok {
				continue
			}
			signature, ok := formatSignatures[importName(name)]
			if !ok || signature.Argument < 0 || signature.Argument >= len(arguments) {
				continue
			}
			formatValue, ok := index.registerAt(block.ID, position, arguments[signature.Argument], 0)
			if !ok {
				continue
			}
			formatAddress, ok := index.constant(formatValue, 0)
			if !ok {
				continue
			}
			format, ok := artifact.StringAt(formatAddress, 512)
			if !ok || !strings.Contains(format, "%") {
				continue
			}
			directives := parseFormatDirectives(format)
			if len(directives) == 0 {
				continue
			}
			call := FormatCall{
				Site: instruction.Address, Function: function.Address, FunctionName: function.Name,
				Callee: target, CalleeName: importName(name), Format: format, FormatAddress: formatAddress,
			}
			needed := 0
			for _, directive := range directives {
				needed += directive.Consumes
			}
			var values []uint64
			var resolved []bool
			var texts []string
			for offset := 1; offset <= needed; offset++ {
				register := signature.Argument + offset
				values = append(values, 0)
				resolved = append(resolved, false)
				texts = append(texts, "")
				if register >= len(arguments) {
					continue
				}
				value, found := index.registerAt(block.ID, position, arguments[register], 0)
				if !found {
					continue
				}
				constant, found := index.constant(value, 0)
				if !found {
					continue
				}
				values[len(values)-1] = constant
				resolved[len(resolved)-1] = true
				if text, isString := artifact.StringAt(constant, 256); isString {
					texts[len(texts)-1] = text
				}
			}
			position := 0
			for _, directive := range directives {
				for star := 0; star < directive.Consumes-1; star++ {
					if position < len(values) {
						call.Arguments = append(call.Arguments, FormatArgument{
							Index: len(call.Arguments), Directive: "*", Value: values[position], Resolved: resolved[position],
						})
						position++
					}
				}
				if position >= len(values) {
					break
				}
				argument := FormatArgument{
					Index: len(call.Arguments), Directive: directive.Text,
					Value: values[position], Text: texts[position], Resolved: resolved[position],
				}
				call.Arguments = append(call.Arguments, argument)
				position++
			}
			call.Expansion = expandFormat(format, call.Arguments)
			if signature.Builds {
				call.BuiltCommand = call.Expansion
			}
			calls = append(calls, call)
		}
	}
	return calls
}

// directCallTarget returns the target of a direct call: a symbolic name when
// the parser recognized the import, otherwise the constant address. An
// indirect call has neither.
func directCallTarget(artifact *core.Artifact, instruction core.Instruction) (uint64, string, bool) {
	operand := instruction.Operands[0]
	switch operand.Kind {
	case core.OperandSymbol:
		return 0, operand.Name, operand.Name != ""
	case core.OperandConstant:
		if operand.Type.Kind != core.TypePointer {
			return 0, "", false
		}
		value := literalOperand(operand)
		if value == 0 {
			return 0, "", false
		}
		return value, symbolNameAt(artifact, value), true
	}
	return 0, "", false
}

// symbolNameAt resolves a call target to a symbol or a PLT stub name.
func symbolNameAt(artifact *core.Artifact, address uint64) string {
	if artifact == nil || artifact.Image == nil {
		return ""
	}
	if symbol, ok := artifact.Image.SymbolAt(address); ok && symbol.Name != "" {
		return symbol.Name
	}
	if artifact.Hints != nil {
		for _, entry := range artifact.Hints.PLTTargets {
			if entry.Address == address && entry.Name != "" {
				return entry.Name
			}
		}
	}
	return ""
}

// formatDirective is one conversion of a format string.
type formatDirective struct {
	Text     string
	Verb     byte
	Consumes int
}

// parseFormatDirectives scans a printf format. Consumes counts the values the
// directive reads, including the width and precision stars.
func parseFormatDirectives(format string) []formatDirective {
	var directives []formatDirective
	for index := 0; index < len(format); index++ {
		if format[index] != '%' {
			continue
		}
		start := index
		index++
		if index < len(format) && format[index] == '%' {
			continue
		}
		consumes := 1
		for index < len(format) && strings.IndexByte("-+ #0'", format[index]) >= 0 {
			index++
		}
		if index < len(format) && format[index] == '*' {
			consumes++
			index++
		} else {
			for index < len(format) && format[index] >= '0' && format[index] <= '9' {
				index++
			}
		}
		if index < len(format) && format[index] == '.' {
			index++
			if index < len(format) && format[index] == '*' {
				consumes++
				index++
			} else {
				for index < len(format) && format[index] >= '0' && format[index] <= '9' {
					index++
				}
			}
		}
		for _, length := range []string{"hh", "ll", "h", "l", "j", "z", "t", "L"} {
			if strings.HasPrefix(format[index:], length) {
				index += len(length)
				break
			}
		}
		if index >= len(format) {
			break
		}
		verb := format[index]
		if !strings.ContainsRune("diouxXeEfFgGaAcspn", rune(verb)) {
			index = start
			continue
		}
		directives = append(directives, formatDirective{Text: format[start : index+1], Verb: verb, Consumes: consumes})
	}
	return directives
}

// expandFormat substitutes each resolved argument for its directive. An
// unresolved value becomes <?>, so the output never claims a value the
// analysis did not recover.
func expandFormat(format string, arguments []FormatArgument) string {
	var builder strings.Builder
	argument := 0
	for index := 0; index < len(format); index++ {
		if format[index] != '%' {
			builder.WriteByte(format[index])
			continue
		}
		directive := matchingDirective(format, index)
		if directive == nil {
			builder.WriteByte(format[index])
			continue
		}
		if directive.Text == "%%" {
			builder.WriteByte('%')
			index++
			continue
		}
		for star := 0; star < directive.Consumes-1; star++ {
			if argument < len(arguments) {
				argument++
			}
		}
		if argument >= len(arguments) {
			builder.WriteString("<?>")
		} else if value, ok := renderArgument(directive.Verb, arguments[argument]); ok {
			builder.WriteString(value)
		} else {
			builder.WriteString("<?>")
		}
		argument++
		index += len(directive.Text) - 1
	}
	return strings.TrimSpace(builder.String())
}

func matchingDirective(format string, start int) *formatDirective {
	if start+1 < len(format) && format[start+1] == '%' {
		return &formatDirective{Text: "%%", Verb: '%'}
	}
	for _, directive := range parseFormatDirectives(format[start:]) {
		if strings.HasPrefix(format[start:], directive.Text) {
			return &directive
		}
	}
	return nil
}

func renderArgument(verb byte, argument FormatArgument) (string, bool) {
	if !argument.Resolved {
		return "", false
	}
	switch verb {
	case 's':
		if argument.Text == "" {
			return "", false
		}
		return argument.Text, true
	case 'c':
		return string(rune(argument.Value & 0xff)), true
	case 'd', 'i':
		return strconv.FormatInt(int64(argument.Value), 10), true
	case 'u':
		return strconv.FormatUint(argument.Value, 10), true
	case 'x':
		return strconv.FormatUint(argument.Value, 16), true
	case 'X':
		return strings.ToUpper(strconv.FormatUint(argument.Value, 16)), true
	case 'o':
		return strconv.FormatUint(argument.Value, 8), true
	case 'p':
		return fmt.Sprintf("0x%x", argument.Value), true
	}
	return "", false
}
