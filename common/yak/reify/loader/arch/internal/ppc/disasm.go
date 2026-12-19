package ppc

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func disassemble(ctx context.Context, profile Profile, request core.ParseRequest) (*core.Disassembly, error) {
	if request.Reader == nil || request.Reader.Size() == 0 {
		return nil, fmt.Errorf("%s: empty code region", profile.Name)
	}
	diagnostics := &diagnostics{profile: profile}
	decoded, err := decodeInstructions(ctx, profile, request, diagnostics)
	if err != nil {
		return nil, err
	}
	if len(decoded) == 0 {
		return nil, fmt.Errorf("%s: no instruction decoded at 0x%x", profile.Name, request.Address)
	}
	end := request.Address + uint64(request.Reader.Size())
	functions, blockIDs := buildFunctions(profile, decoded, request.Address, end, diagnostics)
	_ = liftFunctions(profile, request.Target, functions, blockIDs, diagnostics)
	text := renderAssembly(decoded, request.Target.ByteOrder)
	return &core.Disassembly{
		Text:         text,
		Lines:        disassemblyLines(text, decoded, request.Target.ByteOrder),
		Instructions: len(decoded),
		Diagnostics:  diagnostics.finish(),
	}, nil
}

// renderAssembly prints one instruction per line. PowerPC has a single assembly
// syntax, so the requested dialect does not change the text.
func renderAssembly(decoded []instruction, order core.ByteOrder) string {
	var text strings.Builder
	var byteOrder binary.ByteOrder = binary.BigEndian
	if order == core.LittleEndian {
		byteOrder = binary.LittleEndian
	}
	for _, ins := range decoded {
		mnemonic := mnemonicText(ins)
		if ins.undefined {
			mnemonic = fmt.Sprintf(".long 0x%08x", ins.raw)
		}
		fmt.Fprintf(&text, "0x%x  %-16s  %s\n", ins.address, formatInstruction(ins.raw, byteOrder), mnemonic)
	}
	return text.String()
}

func formatInstruction(raw uint32, order binary.ByteOrder) string {
	var buffer [4]byte
	order.PutUint32(buffer[:], raw)
	return fmt.Sprintf("%02x %02x %02x %02x", buffer[0], buffer[1], buffer[2], buffer[3])
}

// mnemonicText renders one instruction. PowerPC prints the branch-register forms
// with their condition and option fields, which hides the common aliases; the
// aliases are restored so the text matches the assembler spelling.
func mnemonicText(ins instruction) string {
	text := ins.inst.String()
	name := normalize(opName(ins.inst.Op))
	if simplified, ok := conditionalBranchText(ins); ok {
		return simplified
	}
	switch name {
	case "bclr":
		// bclr 20, 0, 0 is blr; bclr 20, 1, 0 is blrl.
		if strings.HasPrefix(text, "bclr 20, Cond0") || strings.HasPrefix(text, "bclr 20,") {
			if strings.Contains(text, ", 0") && !strings.Contains(text, ", 1") {
				return "blr"
			}
			return "bclrl"
		}
	case "bcctr":
		return strings.Replace(text, "bcctr 20,", "bctr", 1)
	}
	return text
}

// conditionalBranchText renders BC with the extended mnemonic the assembler
// prints (bgt, bne, bdnz, ...). The library spelling drops the mnemonic and
// leaves only "12, Cond0GT, PC+0x334".
func conditionalBranchText(ins instruction) (string, bool) {
	if ins.undefined || ins.raw>>26 != 16 {
		return "", false
	}
	bo := (ins.raw >> 21) & 0x1f
	bi := (ins.raw >> 16) & 0x1f
	displacement := int64(int16(uint16(ins.raw & 0xfffc)))
	absolute := ins.raw&2 != 0
	link := ins.raw&1 != 0
	target := uint64(displacement)
	if !absolute {
		target = ins.address + uint64(displacement)
	}
	ignoreCondition := bo&0x10 != 0
	noDecrement := bo&0x04 != 0
	var name string
	switch {
	case ignoreCondition && noDecrement:
		name = "b"
	case ignoreCondition:
		name = "bdnz"
		if bo&0x02 != 0 {
			name = "bdz"
		}
	case noDecrement:
		names := [4]string{"lt", "gt", "eq", "so"}
		if bo&0x08 == 0 {
			names = [4]string{"ge", "le", "ne", "ns"}
		}
		name = "b" + names[bi&3]
	default:
		return "", false
	}
	if link {
		name += "l"
	}
	if absolute {
		name += "a"
	}
	if noDecrement && !ignoreCondition {
		return fmt.Sprintf("%s cr%d, 0x%x", name, bi/4, target), true
	}
	return fmt.Sprintf("%s 0x%x", name, target), true
}

// disassemblyLines pairs each rendered line with the decoded instruction.
func disassemblyLines(text string, decoded []instruction, order core.ByteOrder) []core.DisassemblyLine {
	lines := core.SplitTextLines(text)
	out := make([]core.DisassemblyLine, 0, len(decoded))
	var buffer [4]byte
	byteOrder := coreByteOrder(order)
	for index, ins := range decoded {
		line := core.DisassemblyLine{Address: ins.address, Size: uint32(ins.size)}
		if index < len(lines) {
			line.Text = lines[index]
		}
		byteOrder.PutUint32(buffer[:], ins.raw)
		line.Bytes = append([]byte(nil), buffer[:ins.size]...)
		out = append(out, line)
	}
	return out
}

func coreByteOrder(order core.ByteOrder) binary.ByteOrder {
	if order == core.LittleEndian {
		return binary.LittleEndian
	}
	return binary.BigEndian
}
