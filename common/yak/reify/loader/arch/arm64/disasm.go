package arm64

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"

	"golang.org/x/arch/arm64/arm64asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func (Parser) Disassemble(ctx context.Context, request core.ParseRequest) (*core.Disassembly, error) {
	if err := (Parser{}).Check(request.Target); err != nil {
		return nil, err
	}
	if request.Reader == nil || request.Reader.Size() == 0 {
		return nil, fmt.Errorf("arm64: empty code region")
	}
	diagnostics := &diagnostics{}
	decoded, err := decode(ctx, request, diagnostics)
	if err != nil {
		return nil, err
	}
	if len(decoded) == 0 {
		message := fmt.Sprintf("arm64: no instruction decoded at 0x%x", request.Address)
		if len(diagnostics.items) > 0 {
			message += ": " + diagnostics.items[0].Message
		}
		return nil, fmt.Errorf("%s", message)
	}
	end := request.Address + uint64(request.Reader.Size())
	functions, blockIDs := buildFunctions(decoded, request.Address, end, diagnostics)
	// Assembly and LowIR are two views of the same pipeline. Lift anyway so a
	// region cannot look clean only because the caller asked for text.
	_ = liftFunctions(request.Target, functions, blockIDs, request.Relocations, diagnostics)
	text := renderAssembly(decoded)
	return &core.Disassembly{
		Text:         text,
		Lines:        disassemblyLines(text, decoded),
		Instructions: len(decoded),
		Diagnostics:  diagnostics.finish(),
	}, nil
}

// renderAssembly prints one instruction per line. AArch64 has a single
// assembly syntax, so the requested dialect does not change the text.
func renderAssembly(decoded []instruction) string {
	var text strings.Builder
	for _, ins := range decoded {
		mnemonic := ins.text
		switch {
		case ins.undefined:
			mnemonic = fmt.Sprintf("udf #%#x", ins.immediate)
		case ins.pstate, ins.lse, ins.cssc != nil, ins.extVec != nil:
			// Already rendered by the local decoder.
		case mnemonic == "":
			mnemonic = strings.TrimSpace(arm64asm.GNUSyntax(ins.inst))
		}
		fmt.Fprintf(&text, "0x%x  %-32s  %s\n", ins.address, formatInstruction(ins.raw), mnemonic)
	}
	return text.String()
}

func formatInstruction(raw uint32) string {
	return fmt.Sprintf("%02x %02x %02x %02x",
		byte(raw), byte(raw>>8), byte(raw>>16), byte(raw>>24))
}

// disassemblyLines pairs each rendered line with the decoded instruction.
func disassemblyLines(text string, decoded []instruction) []core.DisassemblyLine {
	lines := core.SplitTextLines(text)
	out := make([]core.DisassemblyLine, 0, len(decoded))
	var buffer [4]byte
	for index, ins := range decoded {
		line := core.DisassemblyLine{Address: ins.address, Size: uint32(ins.size)}
		if index < len(lines) {
			line.Text = lines[index]
		}
		binary.LittleEndian.PutUint32(buffer[:], ins.raw)
		line.Bytes = append([]byte(nil), buffer[:ins.size]...)
		out = append(out, line)
	}
	return out
}
