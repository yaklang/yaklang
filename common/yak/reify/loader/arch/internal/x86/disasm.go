package x86

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/arch/x86/x86asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func disassemble(ctx context.Context, profile Profile, request core.ParseRequest) (*core.Disassembly, error) {
	if err := profile.Check(request.Target); err != nil {
		return nil, err
	}
	if request.Reader == nil || request.Reader.Size() == 0 {
		return nil, fmt.Errorf("%s: empty code region", profile.Name)
	}
	diagnostics := &diagnostics{profile: profile}
	scratch := parseBuffers.Get().(*parseScratch)
	defer scratch.release()
	prog, err := decodeReachable(ctx, profile, request, diagnostics, true)
	if err != nil {
		return nil, err
	}
	if len(prog.decoded) == 0 {
		for _, item := range diagnostics.items {
			if item.Code == "data-in-code" {
				return &core.Disassembly{Diagnostics: diagnostics.finish()}, nil
			}
		}
		message := fmt.Sprintf("%s: no instruction decoded at 0x%x", profile.Name, request.Address)
		if len(diagnostics.items) > 0 {
			message += ": " + diagnostics.items[0].Message
		}
		return nil, fmt.Errorf("%s", message)
	}
	functions, blockIDs, err := buildFunctions(ctx, profile, prog, request, diagnostics)
	if err != nil {
		return nil, err
	}
	// Assembly and LowIR are two views of the same decode-and-lift pipeline.
	// Report lift diagnostics in both modes so a region cannot look clean only
	// because the caller asked for text.
	if _, err := liftFunctionsWithScratch(ctx, scratch, profile, request.Target, functions, blockIDs, prog, request, diagnostics); err != nil {
		return nil, err
	}
	text := renderAssembly(profile, prog.decoded, request.Syntax)
	return &core.Disassembly{
		Text:         text,
		Lines:        disassemblyLines(text, prog.decoded),
		Instructions: len(prog.decoded),
		Diagnostics:  diagnostics.finish(),
	}, nil
}

const hexDigits = "0123456789abcdef"

func renderAssembly(profile Profile, decoded []instruction, syntax core.AsmSyntax) string {
	var text strings.Builder
	text.Grow(len(decoded) * 48)
	var addrBuf [20]byte
	var hexBuf [64]byte
	for _, instruction := range decoded {
		text.WriteString("0x")
		text.Write(strconv.AppendUint(addrBuf[:0], instruction.address, 16))
		text.WriteString("  ")
		hexLen := len(instruction.raw) * 3
		if hexLen > 0 {
			hexLen--
		}
		if hexLen <= len(hexBuf) {
			pos := 0
			for index, value := range instruction.raw {
				if index > 0 {
					hexBuf[pos] = ' '
					pos++
				}
				hexBuf[pos] = hexDigits[value>>4]
				hexBuf[pos+1] = hexDigits[value&0x0f]
				pos += 2
			}
			text.Write(hexBuf[:hexLen])
		} else {
			hexStr := formatInstructionBytes(instruction.raw)
			hexLen = len(hexStr)
			text.WriteString(hexStr)
		}
		for pad := hexLen; pad < 24; pad++ {
			text.WriteByte(' ')
		}
		text.WriteString("  ")
		text.WriteString(instruction.text(profile, syntax))
		text.WriteByte('\n')
	}
	return text.String()
}

func (i instruction) text(profile Profile, syntax core.AsmSyntax) string {
	if i.endbr != "" {
		return i.endbr
	}
	if i.vector != nil {
		return vectorText(i.vector)
	}
	// Multi-byte NOP padding encodes its length in the ModRM/SIB bytes. The CPU
	// does not read that memory, so printing "nopw %cs:(...)" is misleading.
	if i.inst.Op == x86asm.NOP {
		return "nop"
	}
	var out string
	if syntax == core.AsmSyntaxATT {
		out = x86asm.GNUSyntax(i.inst, i.address, nil)
	} else {
		out = x86asm.IntelSyntax(i.inst, i.address, nil)
	}
	if strings.HasPrefix(out, "cmpsd_xmm ") {
		out = "cmpsd " + out[len("cmpsd_xmm "):]
	} else if strings.HasPrefix(out, "movsd_xmm ") {
		out = "movsd " + out[len("movsd_xmm "):]
	}
	return out
}

func formatInstructionBytes(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	buf := make([]byte, len(raw)*3-1)
	pos := 0
	for index, value := range raw {
		if index > 0 {
			buf[pos] = ' '
			pos++
		}
		buf[pos] = hexDigits[value>>4]
		buf[pos+1] = hexDigits[value&0x0f]
		pos += 2
	}
	return string(buf)
}

// disassemblyLines pairs each rendered line with the decoded instruction.
func disassemblyLines(text string, decoded []instruction) []core.DisassemblyLine {
	lines := core.SplitTextLines(text)
	out := make([]core.DisassemblyLine, 0, len(decoded))
	for index, ins := range decoded {
		line := core.DisassemblyLine{Address: ins.address, Size: uint32(ins.size)}
		if index < len(lines) {
			line.Text = lines[index]
		}
		if len(ins.raw) > 0 {
			line.Bytes = append([]byte(nil), ins.raw...)
		}
		out = append(out, line)
	}
	return out
}
