package csource

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// All views cover the same bytes. Do not split a stack slot that can be
// accessed at more than one width or whose address escapes through frame.
type frameView struct {
	field, declaration string
	width              int64
}

var frameViews = [...]frameView{
	{"bytes", "uint8_t", 1},
	{"i8", "int8_t", 1},
	{"ch", "char", 1},
	{"u16", "uint16_t", 2},
	{"i16", "int16_t", 2},
	{"u32", "uint32_t", 4},
	{"i32", "int32_t", 4},
	{"u64", "uint64_t", 8},
	{"i64", "int64_t", 8},
	{"ptr", "void *", 8},
	{"v128", "__reify_v128_t", 16},
}

// Use an element only for a complete, aligned scalar access inside the
// original frame. Dynamic, partial and unaligned addresses keep byte offsets.
func (e *ssaEmitter) frameElement(info addressInfo, t *CType) (string, bool) {
	if info.base != "frame" || info.local != nil || info.isAbsolute || info.index != "" || t == nil || e.frameStorage == "" || (t.Alias != "" && t.Kind != TypeVec128) {
		return "", false
	}
	offset := e.frameSize + info.disp
	width := t.SizeBytes()
	if width <= 0 || offset < 0 || info.disp > -width || offset%width != 0 {
		return "", false
	}
	if t.Kind == TypePointer {
		if e.p == nil || e.p.pointerSize != width {
			return "", false
		}
		for i, view := range frameViews {
			if view.width == width && view.declaration == "void *" {
				e.frameAccesses[i] = true
				return fmt.Sprintf("%s.%s[%d]", e.frameStorage, view.field, offset/width), true
			}
		}
		return "", false
	}
	if t.Kind == TypeVec128 {
		if width != 16 || offset%16 != 0 {
			return "", false
		}
		for i, view := range frameViews {
			if view.width == 16 && view.declaration == "__reify_v128_t" {
				e.frameAccesses[i] = true
				return fmt.Sprintf("%s.%s[%d]", e.frameStorage, view.field, offset/width), true
			}
		}
		return "", false
	}
	if (t.Kind != TypeUInt && t.Kind != TypeInt && t.Kind != TypeChar) || t.Bits != width*8 {
		return "", false
	}
	name := CTypeName(t)
	for i, view := range frameViews {
		if view.width == width && view.declaration == name {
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

// Reject frames exposed through a byte pointer, including computed
// addresses and escaped slots. Ignore dead copies of a frame address
// only when every occurrence of their destination is a write.
func (e *ssaEmitter) privateWordFrame(body string, counts map[string]*valueNameUse) bool {
	if !e.frameUsed || e.frameStorage == "" || !strings.Contains(body, e.frameStorage+".u64[") {
		return false
	}
	for i, used := range e.frameAccesses {
		if used && frameViews[i].declaration != "uint64_t" {
			return false
		}
	}
	var ignored []textEdit
	for _, site := range e.copySites {
		if site.source == "frame" {
			if n := counts[site.target]; n != nil && n.all == n.writes {
				ignored = append(ignored, site.textEdit)
			}
		}
	}
	return !bodyIdentifiers(applyTextEdits(body, ignored))["frame"]
}

// The machine model keeps a reload after a store through an unknown
// pointer. In the generated function a private frame cannot be reached
// through that pointer. Require one aligned word store at entry and
// replace only later reads of an unchanged argument of the same type.
func (e *ssaEmitter) planFrameArguments(body string, counts map[string]*valueNameUse, shared map[string]bool) {
	if e.savedArgs != nil || e.model == nil || e.model.HasDWARF || e.p.pointerSize != 8 || e.fn == nil || e.fn.EnterBlock == 0 ||
		len(e.startEffect) != 0 || !e.privateWordFrame(body, counts) {
		return
	}
	entry := e.blocks[e.fn.EnterBlock]
	if entry == nil || len(entry.Preds) > 0 || strings.Contains(body, "&"+e.frameStorage) {
		return
	}
	type home struct {
		store    *ssamachine.Effect
		loads    []int64
		conflict bool
	}
	homes := make(map[int64]*home)
	word := unsignedType(8)
	for _, list := range e.effects {
		for _, fx := range list {
			// A marker must identify one read even when the other effect
			// is outside the frame.
			if fx.Kind == ssamachine.Load && fx.Result != nil {
				if id := fx.Result.GetId(); e.loadResultIDs[id] && e.loadResults[id] != fx {
					return
				}
			}
			if fx.Address == nil {
				continue
			}
			info := e.analyze(fx.Address, 0)
			if info.failed {
				return
			}
			if info.base != "frame" {
				continue
			}
			if info.index != "" || fx.Bytes != nil || fx.Signed || fx.Width != 64 || info.disp%8 != 0 {
				return
			}
			if info.local != nil || info.disp >= 0 || info.disp < -e.frameSize {
				continue
			}
			h := homes[info.disp]
			if h == nil {
				h = &home{}
				homes[info.disp] = h
			}
			if fx.Kind == ssamachine.Store {
				if fx.Value == nil || fx.After == nil || fx.Block == nil || fx.Block.GetId() != e.fn.EnterBlock || h.store != nil {
					h.conflict = true
					continue
				}
				h.store = fx
				continue
			}
			if fx.Result == nil || fx.Block == nil || fx.Block.GetId() == e.fn.EnterBlock {
				h.conflict = true
				continue
			}
			h.loads = append(h.loads, fx.Result.GetId())
		}
	}
	e.savedArgs = make(map[*ssamachine.Effect]bool)
	for _, h := range homes {
		if h.conflict || h.store == nil || len(h.loads) == 0 {
			continue
		}
		id := h.store.Value.GetId()
		name := e.paramNames[id]
		if e.aliasIDs[id] != 0 || !e.isParamName(name) || !sameCType(e.declNameTypes[name], word) || strings.Contains(body, " "+name+" = ") || strings.Contains(body, "&"+name) {
			continue
		}
		for other, dst := range e.written {
			if dst == name && other != id {
				h.conflict = true
			}
		}
		for _, load := range h.loads {
			if load == id {
				continue
			}
			dst := e.valueName(load)
			if fx := e.loadResults[load]; fx == nil || fx.After == nil || e.deadLoads[load] || e.aliasIDs[load] != 0 ||
				e.isParamName(dst) || shared[dst] || !e.savedCallUse(load) || !sameCType(e.declNameTypes[dst], word) {
				h.conflict = true
				break
			}
		}
		if h.conflict {
			continue
		}
		if e.savedOrigins == nil {
			e.savedOrigins = make(map[int64][2]int64)
		}
		for _, load := range h.loads {
			if load != id {
				e.savedArgs[h.store] = true
				e.savedOrigins[load] = [2]int64{h.store.After.GetId(), e.loadResults[load].After.GetId()}
				e.deadLoads[load] = true
				delete(e.inlineLoads, load)
				e.aliasIDs[load] = id
			}
		}
	}
}

// Only a direct argument goes through the expression renderer, which
// attaches both origins. Address analysis and phi copies can read a
// materialized name directly, so keep their loads.
func (e *ssaEmitter) savedCallUse(id int64) bool {
	uses := e.live[id]
	if len(uses) != 1 || uses[0].edge || uses[0].effect || e.pointerAlias[id] != nil {
		return false
	}
	for _, target := range e.aliasIDs {
		if target == id {
			return false
		}
	}
	call, ok := ssa.ToCall(e.instructionValue(uses[0].at))
	if !ok || !slices.Contains(e.renderedArgs(call), id) {
		return false
	}
	method, _ := call.GetValueById(call.Method)
	_, direct := method.(*ssa.Function)
	return direct
}

var frameDisplacement = regexp.MustCompile(`\(frame - 0x([0-9a-f]+)\)`)

// When a frame already has typed views and one constant byte address,
// point to that byte directly. This runs after escape and liveness checks.
func (e *ssaEmitter) inlineFrameAddress(firstRange int) {
	if !e.frameUsed || e.frameSize <= 0 || e.frameStorage == "" || e.model == nil || e.model.HasDWARF {
		return
	}
	body := e.body.String()
	m := frameDisplacement.FindStringSubmatchIndex(body)
	if m == nil || !strings.Contains(body, e.frameStorage+".") || bodyIdentifiers(body[:m[0]] + " " + body[m[1]:])["frame"] {
		return
	}
	n, err := strconv.ParseInt(body[m[2]:m[3]], 16, 64)
	if err != nil || n > e.frameSize {
		return
	}
	line := strings.LastIndexByte(body[:m[0]], '\n') + 1
	end := strings.IndexByte(body[m[1]:], '\n')
	if end < 0 || strings.ContainsAny(body[line:m[1]+end], "'\"") || strings.Contains(body[line:m[1]+end], "/*") {
		return
	}
	replacement := fmt.Sprintf("(%s.bytes + %d)", e.frameStorage, e.frameSize-n)
	if m[0]-line+len(replacement)+end > maxSourceLine {
		return
	}
	e.editBody(firstRange, []textEdit{{m[0], m[1], replacement}})
}
