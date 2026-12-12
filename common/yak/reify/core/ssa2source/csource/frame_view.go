package csource

import "fmt"

// All views cover the same bytes. Do not split a stack slot that can be
// accessed at more than one width or whose address escapes through frame.
type frameView struct {
	field, declaration string
	width              int64
}

var frameViews = [...]frameView{
	{"bytes", "uint8_t", 1},
	{"u16", "uint16_t", 2},
	{"u32", "uint32_t", 4},
	{"u64", "uint64_t", 8},
	{"ptr", "void *", 8},
}

// Use an element only for a complete, aligned scalar access inside the
// original frame. Dynamic, partial and unaligned addresses keep byte offsets.
func (e *ssaEmitter) frameElement(info addressInfo, t *CType) (string, bool) {
	if info.base != "frame" || info.local != nil || info.isAbsolute || info.index != "" || t == nil || t.Alias != "" || e.frameStorage == "" {
		return "", false
	}
	if e.frame.FPSet && e.frame.FP != 0 {
		return "", false
	}
	offset := e.frameSize + info.disp
	width := t.SizeBytes()
	if width <= 0 || offset < 0 || info.disp > -width || offset%width != 0 {
		return "", false
	}
	if t.Kind == TypePointer {
		if !isVoidPointerCType(t) || e.p == nil || e.p.pointerSize != width {
			return "", false
		}
	} else if t.Kind != TypeUInt || t.Bits != width*8 {
		return "", false
	}
	for i, view := range frameViews {
		if view.width == width && view.declaration == CTypeName(t) {
			e.frameAccesses[i] = true
			return fmt.Sprintf("%s.%s[%d]", e.frameStorage, view.field, offset/width), true
		}
	}
	return "", false
}

func (e *ssaEmitter) writeFrame(used map[string]bool) {
	if e.frameSize <= 0 {
		return
	}
	if e.frameStorage == "" || !used[e.frameStorage] {
		if e.frameUsed && used["frame"] {
			fmt.Fprintf(&e.out, "    uint8_t *frame = (uint8_t[%d]){0} + %d;\n", e.frameSize, e.frameSize)
		}
		return
	}
	fmt.Fprintf(&e.out, "    union { uint8_t bytes[%d];", e.frameSize)
	for i, v := range frameViews {
		if i > 0 && e.frameAccesses[i] {
			fmt.Fprintf(&e.out, " %s %s[%d];", v.declaration, v.field, e.frameSize/v.width)
		}
	}
	fmt.Fprintf(&e.out, " } %s = {0};\n", e.frameStorage)
	if used["frame"] {
		fmt.Fprintf(&e.out, "    uint8_t *frame = %s.bytes + %d;\n", e.frameStorage, e.frameSize)
	}
}
