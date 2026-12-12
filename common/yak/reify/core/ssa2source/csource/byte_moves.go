package csource

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
)

func (e *ssaEmitter) writeByteDeclarations(used map[string]bool) {
	if len(e.byteNames) == 0 {
		return
	}
	var decls []string
	for _, effect := range e.machine.Effects[e.fn] {
		if effect.Kind == ssamachine.Load && effect.Bytes != nil {
			name := e.byteNames[effect.Bytes]
			if name != "" && used[name] {
				decls = append(decls, fmt.Sprintf("%s[%d]", name, effect.Width/8))
			}
		}
	}
	if len(decls) != 0 {
		fmt.Fprintf(&e.out, "    uint8_t %s;\n", strings.Join(decls, ", "))
	}
}

// A byte transfer can cross several fields. Offset from the owning object,
// never from the address of its first field.
func (e *ssaEmitter) byteMoveAddress(info addressInfo, width int64) string {
	if info.failed || width <= 0 {
		return ""
	}
	if info.isAbsolute {
		info.absolute += uint64(info.disp)
		if blob, offset, ok := e.data.ensure(info.absolute); ok {
			if offset > blob.size || uint64(width) > blob.size-offset {
				return ""
			}
			return e.data.pointerExpr(blob, offset)
		}
		return fmt.Sprintf("((void *)(uintptr_t)0x%xULL)", info.absolute)
	}
	base := info.base
	if info.local != nil {
		info.disp -= info.local.Offset
		if info.disp < 0 || info.disp > info.local.Local.Size-width {
			return ""
		}
		base = "&" + info.local.Name
	} else if base == "" {
		base = info.raw
	}
	if base == "" || base == "0" {
		return ""
	}
	if base != "frame" {
		base = "((uint8_t *)(" + base + "))"
	}
	if info.index != "" {
		base = fmt.Sprintf("(%s + (%s) * %d)", base, e.indexText(info.index), info.stride)
	}
	return offsetExpression(base, info.disp)
}

func (e *ssaEmitter) emitByteMove(fx *ssamachine.Effect, info addressInfo) {
	width := int64(fx.Width / 8)
	address := e.byteMoveAddress(info, width)
	if address == "" {
		if fx.Kind == ssamachine.Load {
			delete(e.byteNames, fx.Bytes)
		}
		return
	}
	if fx.Bytes.Zero {
		e.writeStatement(fmt.Sprintf("%smemset(%s, 0, %d);", e.pad(), address, width))
		return
	}
	name := e.byteNames[fx.Bytes]
	if name == "" {
		return
	}
	dst, src := address, name
	if fx.Kind == ssamachine.Load {
		dst, src = src, dst
	}
	e.writeStatement(fmt.Sprintf("%smemcpy(%s, %s, %d);", e.pad(), dst, src, width))
}
