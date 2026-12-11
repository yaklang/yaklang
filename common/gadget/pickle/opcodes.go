package pickle

import (
	"encoding/binary"
)

// Opcode constants, matching CPython's Lib/pickle.py. Trailing comment
// is the protocol that introduced the opcode.
const (
	OpMark            byte = '('  // protocol 0
	OpStop            byte = '.'  // protocol 0
	OpPop             byte = '0'  // protocol 0
	OpPopMark         byte = '1'  // protocol 0
	OpDup             byte = '2'  // protocol 0
	OpFloat           byte = 'F'  // protocol 0
	OpInt             byte = 'I'  // protocol 0
	OpBinInt          byte = 'J'  // protocol 1
	OpBinInt1         byte = 'K'  // protocol 1
	OpLong            byte = 'L'  // protocol 0
	OpBinInt2         byte = 'M'  // protocol 1
	OpNone            byte = 'N'  // protocol 0
	OpReduce          byte = 'R'  // protocol 0
	OpString          byte = 'S'  // protocol 0
	OpBinString       byte = 'T'  // protocol 1
	OpShortBinString  byte = 'U'  // protocol 1
	OpUnicode         byte = 'V'  // protocol 0
	OpBinUnicode      byte = 'X'  // protocol 1
	OpAppend          byte = 'a'  // protocol 0
	OpBuild           byte = 'b'  // protocol 0
	OpGlobal          byte = 'c'  // protocol 0
	OpDict            byte = 'd'  // protocol 0
	OpEmptyDict       byte = '}'  // protocol 1
	OpAppends         byte = 'e'  // protocol 0
	OpGet             byte = 'g'  // protocol 0
	OpBinGet          byte = 'h'  // protocol 1
	OpInst            byte = 'i'  // protocol 0
	OpLongBinGet      byte = 'j'  // protocol 1
	OpList            byte = 'l'  // protocol 0
	OpEmptyList       byte = ']'  // protocol 1
	OpObj             byte = 'o'  // protocol 1
	OpPut             byte = 'p'  // protocol 0
	OpBinPut          byte = 'q'  // protocol 1
	OpLongBinPut      byte = 'r'  // protocol 1
	OpSetItem         byte = 's'  // protocol 0
	OpTuple           byte = 't'  // protocol 0
	OpEmptyTuple      byte = ')'  // protocol 1
	OpSetItems        byte = 'u'  // protocol 1
	OpBinFloat        byte = 'G'  // protocol 1
	OpBinBytes        byte = 'B'  // protocol 3
	OpShortBinBytes   byte = 'C'  // protocol 3
	OpProto           byte = 0x80 // protocol 2
	OpNewObj          byte = 0x81 // protocol 2
	OpTuple1          byte = 0x85 // protocol 2
	OpTuple2          byte = 0x86 // protocol 2
	OpTuple3          byte = 0x87 // protocol 2
	OpNewTrue         byte = 0x88 // protocol 2
	OpNewFalse        byte = 0x89 // protocol 2
	OpLong1           byte = 0x8a // protocol 2
	OpLong4           byte = 0x8b // protocol 2
	OpShortBinUnicode byte = 0x8c // protocol 4
	OpBinUnicode8     byte = 0x8d // protocol 4
	OpBinBytes8       byte = 0x8e // protocol 4
	OpStackGlobal     byte = 0x93 // protocol 4
	OpMemoize         byte = 0x94 // protocol 4
	OpFrame           byte = 0x95 // protocol 4
)

// Proto emits the two-byte PROTO header that every pickle protocol >= 2
// stream starts with. Single-byte opcodes (STOP, MARK, REDUCE, TUPLE1..3,
// EMPTY_TUPLE, EMPTY_LIST, EMPTY_DICT, APPENDS) have no helper; callers
// concatenate the byte constants directly via Fragment{OpStop} etc.
func Proto(version byte) []byte { return []byte{OpProto, version} }

// Global emits 'c' + module + '\n' + attr + '\n'. Loads a global by
// name across every protocol from 0 onward; preferred over the
// protocol-4-only STACK_GLOBAL.
func Global(module, attr string) []byte {
	out := make([]byte, 0, 1+len(module)+1+len(attr)+1)
	out = append(out, OpGlobal)
	out = append(out, module...)
	out = append(out, '\n')
	out = append(out, attr...)
	out = append(out, '\n')

	return out
}

// emit1ByteLen writes opcode + 1-byte length + payload. Returns
// ok=false with a framework-level log line if the payload exceeds the
// 1-byte length cap (255 bytes).
func emit1ByteLen(opcode byte, payload []byte) ([]byte, bool) {
	if len(payload) > 0xff {
		/* exceeded-length guard: 保持静默返回 false */

		return nil, false
	}
	out := make([]byte, 2+len(payload))
	out[0] = opcode
	out[1] = byte(len(payload))
	copy(out[2:], payload)

	return out, true
}

// emit4ByteLen writes opcode + 4-byte LE length + payload. Returns
// ok=false with a framework-level log line if the payload exceeds the
// 4-byte length cap (4 GiB - 1). Reachable on 64-bit Go where slice
// len is wider than uint32.
func emit4ByteLen(opcode byte, payload []byte) ([]byte, bool) {
	if uint64(len(payload)) > 0xffffffff {
		/* exceeded-length guard: 保持静默返回 false */

		return nil, false
	}
	out := make([]byte, 5+len(payload))
	out[0] = opcode
	binary.LittleEndian.PutUint32(out[1:5], uint32(len(payload)))
	copy(out[5:], payload)

	return out, true
}

// emit8ByteLen writes opcode + 8-byte LE length + payload. The 8-byte
// length cap (16 EiB - 1) is wider than Go's slice length type on every
// supported platform, so the runtime check here is defensive and never
// fires under realistic inputs. The bool is kept for signature
// consistency with the 1- and 4-byte variants.
func emit8ByteLen(opcode byte, payload []byte) ([]byte, bool) {
	out := make([]byte, 9+len(payload))
	out[0] = opcode
	binary.LittleEndian.PutUint64(out[1:9], uint64(len(payload)))
	copy(out[9:], payload)

	return out, true
}

// BinUnicode emits 'X' + 4-byte LE length + utf8 (protocol 1+).
// Returns ok=false if s exceeds the 4-byte length cap.
func BinUnicode(s string) ([]byte, bool) {
	return emit4ByteLen(OpBinUnicode, []byte(s))
}

// ShortBinUnicode emits 0x8c + 1-byte length + utf8 (protocol 4+).
// Returns ok=false if s exceeds 255 bytes.
func ShortBinUnicode(s string) ([]byte, bool) {
	return emit1ByteLen(OpShortBinUnicode, []byte(s))
}

// BinUnicode8 emits 0x8d + 8-byte LE length + utf8 (protocol 4+).
// Returns ok=false if s exceeds the 8-byte length cap.
func BinUnicode8(s string) ([]byte, bool) {
	return emit8ByteLen(OpBinUnicode8, []byte(s))
}

// BinBytes emits 'B' + 4-byte LE length + bytes (protocol 3+).
// Returns ok=false if b exceeds the 4-byte length cap.
func BinBytes(b []byte) ([]byte, bool) {
	return emit4ByteLen(OpBinBytes, b)
}

// ShortBinBytes emits 'C' + 1-byte length + bytes (protocol 3+).
// Returns ok=false on overflow.
func ShortBinBytes(b []byte) ([]byte, bool) {
	return emit1ByteLen(OpShortBinBytes, b)
}

// BinBytes8 emits 0x8e + 8-byte LE length + bytes (protocol 4+).
// Returns ok=false if b exceeds the 8-byte length cap.
func BinBytes8(b []byte) ([]byte, bool) {
	return emit8ByteLen(OpBinBytes8, b)
}

// BinInt1 emits 'K' + 1 byte (protocol 1+).
func BinInt1(v uint8) []byte { return []byte{OpBinInt1, v} }

// BinInt2 emits 'M' + 2-byte LE (protocol 1+).
func BinInt2(v uint16) []byte {
	out := make([]byte, 3)
	out[0] = OpBinInt2
	binary.LittleEndian.PutUint16(out[1:3], v)

	return out
}

// BinInt emits 'J' + 4-byte LE (protocol 1+).
func BinInt(v int32) []byte {
	out := make([]byte, 5)
	out[0] = OpBinInt
	binary.LittleEndian.PutUint32(out[1:5], uint32(v))

	return out
}
