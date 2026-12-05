package ssadb

import (
	"database/sql/driver"
	"encoding/hex"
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
	derivedBlockJSON
	binarySourceHash
)

// Canonical call metadata is sorted by JSON key. Match this exact layout to
// preserve non-default flags, extra keys, formatting and old serializer output.
const callPrefix = `{"call_arg_member":null,"call_args":`
const callMiddle = `,"call_async":false,"call_binding":{},"call_drop_error":false,"call_ellipsis":false,"call_method":`
const compactCallPrefix = `{"call_args":`
const compactCallMiddle = `,"call_method":`
const callSuffix = `,"call_non_virtual":false,"call_unpack":false}`

// JSON strings escape the unit separator. Reserve the raw byte in the stored
// representation so these substitutions can be reversed byte for byte, even
// when the metadata includes arbitrary names, nested objects, or new fields.
var blockJSONKeys = []string{
	`"block_can_be_reached":0,`, `"block_child":null,`, `"block_finish":true,`,
	`"block_parent":0,`, `"block_phis":[],`, `"block_preds":[],`, `"block_succs":[]`,
	`"block_can_be_reached":`, `"block_child":`, `"block_condition":`,
	`"block_condition_inst":`, `"block_condition_meta":`, `"block_condition_values":`,
	`"block_finish":`, `"block_id":`, `"block_insts":`, `"block_name":`,
	`"block_parent":`, `"block_phis":`, `"block_preds":`, `"block_succs":`,
}

func blockJSONReplacers() (*strings.Replacer, *strings.Replacer) {
	encode := make([]string, 0, len(blockJSONKeys)*2)
	decode := make([]string, 0, len(blockJSONKeys)*2)
	for i, key := range blockJSONKeys {
		token := string([]byte{0x1f, byte('A' + i)})
		encode = append(encode, key, token)
		decode = append(decode, token, key)
	}
	return strings.NewReplacer(encode...), strings.NewReplacer(decode...)
}

var compactBlockJSON, expandBlockJSON = blockJSONReplacers()

// Keep the binding comparable so a chunk from the same file shares one
// SQLite parameter, while the driver still stores the value as a BLOB.
type packedSourceHash string

func (hash packedSourceHash) Value() (driver.Value, error) {
	return []byte(hash), nil
}

func encodeSourceHash(hash string) (packedSourceHash, bool) {
	if len(hash) != 32 || strings.ContainsAny(hash, "ABCDEF") {
		return "", false
	}
	var decoded [16]byte
	_, err := hex.Decode(decoded[:], []byte(hash))
	return packedSourceHash(decoded[:]), err == nil
}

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
	case ir.Opcode == 2 && strings.HasPrefix(extra, `{"block_can_be_reached":`) && !strings.ContainsRune(extra, 0x1f):
		extra = compactBlockJSON.Replace(extra)
		flags |= derivedBlockJSON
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
	if flags&derivedBlockJSON != 0 {
		ir.ExtraInformation = expandBlockJSON.Replace(ir.ExtraInformation)
	}
	if flags&binarySourceHash != 0 {
		ir.SourceCodeHash = hex.EncodeToString([]byte(ir.SourceCodeHash))
	}
	ir.StorageFlags = 0
}

func (ir *IrCode) AfterFind() error {
	ir.expandStoredFields()
	return nil
}
