package python2ssa

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Bind the value stored in a statically named ConfigParser option to the
// corresponding read. Keep the public call and its arguments in the IR.
func (b *singleFileBuilder) bindConfigParserOption(method ssa.Value, args pythonArguments, call *ssa.Call) {
	if len(args) < 2 || len(args) > 3 {
		return
	}
	key := method.GetKey()
	if key == nil {
		return
	}
	name := ssa.GetKeyString(key)
	if (name != "get" || len(args) != 2) && (name != "set" || len(args) != 3) {
		return
	}
	for _, arg := range args {
		if arg.name != "" || arg.unpacked != "" {
			return
		}
	}
	instance, ok := ssa.ToCall(method.GetObject())
	if !ok {
		return
	}
	constructor, ok := instance.GetValueById(instance.Method)
	if !ok || !isConfigParserConstructor(constructor) {
		return
	}
	section, sectionKnown := constStringValue(args[0].value)
	option, optionKnown := constStringValue(args[1].value)
	if !sectionKnown || !optionKnown {
		return
	}
	slot := "$python.configparser." + strconv.FormatInt(instance.GetId(), 10) + "." + strconv.Quote(section) + "." + strconv.Quote(strings.ToLower(option))
	if name == "set" {
		b.AssignVariable(b.CreateVariable(slot), args[2].value)
	} else if value := b.PeekValueInThisFunction(slot); value != nil {
		call.Binding["@configparser.option"] = value.GetId()
	}
}

func isConfigParserConstructor(callee ssa.Value) bool {
	if param, ok := ssa.ToParameter(callee); ok && param.IsFreeValue {
		callee = param.GetDefault()
		if callee == nil {
			return false
		}
	}
	if callee.GetName() == "configparser.ConfigParser" {
		return true
	}
	if ssa.GetKeyString(callee.GetKey()) != "ConfigParser" {
		return false
	}
	module := callee.GetObject()
	if param, ok := ssa.ToParameter(module); ok && param.IsFreeValue {
		module = param.GetDefault()
	}
	return module != nil && module.GetName() == "configparser"
}
