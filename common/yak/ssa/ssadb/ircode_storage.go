package ssadb

import (
	"encoding/json"
	"strconv"
	"strings"
)

// These spellings are part of the on-disk format. Unknown opcodes and custom
// labels always retain their literal text.
var storedOpcodeNames = [...]string{
	"UnKnow", "Assert", "BasicBlock", "BinOp", "Call", "ConstInst", "ErrorHandler", "ErrorCatch",
	"ExternLib", "If", "Jump", "Loop", "Make", "Next", "Panic", "Parameter", "FreeValue",
	"ParameterMember", "Phi", "Recover", "Return", "SideEffect", "Switch", "TypeCast", "TypeValue",
	"UnOp", "Undefined", "Function",
}

const (
	derivedOpcode int64 = 1 << iota
	derivedShortName
	derivedConstJSON
	derivedCallJSON
)

// Canonical call metadata is sorted by JSON key. Match this exact layout to
// preserve non-default flags, extra keys, formatting and old serializer output.
const callPrefix = `{"call_arg_member":null,"call_args":`
const callMiddle = `,"call_async":false,"call_binding":{},"call_drop_error":false,"call_ellipsis":false,"call_method":`
const compactCallPrefix = `{"call_args":`
const compactCallMiddle = `,"call_method":`
const callSuffix = `,"call_non_virtual":false,"call_unpack":false}`

func constStringJSON(value string) string {
	quoted, _ := json.Marshal(value)
	return `{"const_value":` + string(quoted) + "}"
}

func (ir *IrCode) storedFields() (opcode, short, extra string, flags int64) {
	opcode, short, extra = ir.OpcodeName, ir.ShortVerboseName, ir.ExtraInformation
	if ir.Opcode >= 0 && ir.Opcode < int64(len(storedOpcodeNames)) && opcode == storedOpcodeNames[ir.Opcode] {
		opcode = ""
		flags |= derivedOpcode
	}
	if strings.HasPrefix(short, "t") && short[1:] == strconv.FormatInt(ir.CodeID, 10) {
		short = ""
		flags |= derivedShortName
	}
	switch {
	case strings.HasPrefix(extra, `{"const_value":`) && extra == constStringJSON(ir.String):
		extra = ""
		flags |= derivedConstJSON
	case strings.HasPrefix(extra, callPrefix) && strings.HasSuffix(extra, callSuffix):
		args, method, ok := strings.Cut(extra[len(callPrefix):len(extra)-len(callSuffix)], callMiddle)
		// The separator is unambiguous for the integer argument array. Other
		// input, including directly constructed IrCode rows, stays inline.
		if ok && !strings.Contains(args, compactCallMiddle) {
			extra = compactCallPrefix + args + compactCallMiddle + method + "}"
			flags |= derivedCallJSON
		}
	}
	return
}

func (ir *IrCode) expandStoredFields() {
	flags := ir.StorageFlags
	if flags == 0 {
		return
	}
	if flags&derivedOpcode != 0 && ir.OpcodeName == "" && ir.Opcode >= 0 && ir.Opcode < int64(len(storedOpcodeNames)) {
		ir.OpcodeName = storedOpcodeNames[ir.Opcode]
	}
	if flags&derivedShortName != 0 && ir.ShortVerboseName == "" {
		ir.ShortVerboseName = "t" + strconv.FormatInt(ir.CodeID, 10)
	}
	if flags&derivedConstJSON != 0 && ir.ExtraInformation == "" {
		ir.ExtraInformation = constStringJSON(ir.String)
	}
	if flags&derivedCallJSON != 0 && strings.HasPrefix(ir.ExtraInformation, compactCallPrefix) && strings.HasSuffix(ir.ExtraInformation, "}") {
		if args, method, ok := strings.Cut(ir.ExtraInformation[len(compactCallPrefix):len(ir.ExtraInformation)-1], compactCallMiddle); ok {
			ir.ExtraInformation = callPrefix + args + callMiddle + method + callSuffix
		}
	}
	ir.StorageFlags = 0
}

func (ir *IrCode) AfterFind() error {
	ir.expandStoredFields()
	return nil
}
