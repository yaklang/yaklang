package csource

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A region describes the transfers available at the current brace depth.
// Falling out of an if reaches its join. Falling out of a loop body repeats
// the loop. Only the innermost loop can supply a break or continue.
type region struct {
	next, header, exit int64
}

func (e *ssaEmitter) emitStructuredBody() {
	// Planning renders trial expressions. Only body reads belong to its source map.
	e.pendingSource = nil
	e.copySites = nil
	clear(e.elementUses)
	clear(e.frameAccesses[:])
	for _, slot := range e.locals {
		slot.spill.reads, slot.spill.writes = 0, 0
	}
	e.edgeTemps = e.edgeTemps[:0]
	e.emitRegion(e.layout, region{})
}

func (e *ssaEmitter) emitRegion(blocks []*flowBlock, scope region) {
	for i, b := range blocks {
		if e.ctx.Err() != nil {
			return
		}
		at := scope
		if i+1 < len(blocks) {
			at.next = blocks[i+1].id
		}
		if len(b.loop) > 0 {
			e.writeStatement(e.pad() + "while (1) {")
			e.indent++
			e.emitRegion(b.loop, region{next: b.id, header: b.id, exit: b.follow})
			e.indent--
			e.writeStatement(e.pad() + "}")
			// Each break has already run its own phi assignments.
			if jump := e.transfer(b.follow, at); jump != "" {
				e.writeStatement(e.pad() + jump)
			}
			continue
		}
		block := e.blocks[b.id]
		term := e.emitBlockContents(block)
		if term == nil {
			continue
		}
		start := e.body.Len()
		switch op := term.(type) {
		case *ssa.Return:
			e.returnValue(op)
		case *ssa.Jump:
			e.emitTransfer(e.planTransfer(block, op.To, at))
		case *ssa.If:
			e.emitBranch(block, op, b.arms, at)
			continue
		}
		e.flushLineNotes()
		e.markSource(start, e.body.Len(), term.GetId())
	}
}

type blockTransfer struct {
	copies []string
	jump   string
}

func (e *ssaEmitter) transfer(to int64, scope region) string {
	switch to {
	case 0, scope.next:
		return ""
	case scope.header:
		return "continue;"
	case scope.exit:
		return "break;"
	}
	return "goto L_" + sanitize(e.blocks[to].GetName()) + ";"
}

func (e *ssaEmitter) planTransfer(from *ssa.BasicBlock, to int64, scope region) blockTransfer {
	target := e.blocks[to]
	if target == nil {
		return blockTransfer{jump: "return 0;"}
	}
	lines := e.edgeCopies(from, target)
	for e.tailReturn[to] {
		if jump, ok := e.silentTerminator(target).(*ssa.Jump); ok {
			next := e.blocks[jump.To]
			lines = append(lines, e.edgeCopies(target, next)...)
			target, to = next, jump.To
			continue
		}
		if text, ok := e.tailReturnText(target); ok {
			if len(lines) > 0 {
				ret, _, _ := e.signature(e.fn)
				return e.returnTransfer(lines, text, ret)
			}
			return blockTransfer{jump: text}
		}
		break
	}
	return blockTransfer{copies: lines, jump: e.transfer(to, scope)}
}

// The last copy on a returning edge has no later reader. When its
// destination has the function's exact return type, the return performs
// the same conversion and the right-hand side still runs exactly once.
func (e *ssaEmitter) returnTransfer(lines []string, jump string, ret *CType) blockTransfer {
	last := len(lines) - 1
	name, rhs, ok := strings.Cut(lines[last], " = ")
	typ := e.declNameTypes[name]
	if _, temp := parseValueName(name); !ok || !temp || e.isParamName(name) || !copyScalar(typ) || !copyScalar(ret) {
		return blockTransfer{copies: lines, jump: jump}
	}
	if jump == "return "+name+";" && Declare(typ, "") == Declare(ret, "") {
		return blockTransfer{copies: lines[:last], jump: "return " + rhs}
	}
	if folded, ok := e.maskedConstantReturn(typ, ret, name, strings.TrimSuffix(rhs, ";"), jump); ok {
		return blockTransfer{copies: lines[:last], jump: folded}
	}
	return blockTransfer{copies: lines, jump: jump}
}

// A masked return can consume a constant on its incoming edge. Use the
// emitter's register view only when a whole pointer cast preserves all
// bits. A narrow assignment or a different return type stays explicit.
func (e *ssaEmitter) maskedConstantReturn(t, ret *CType, name, literal, jump string) (string, bool) {
	if t.Alias != "" || ret.Alias != "" || ret.Kind != TypeUInt || ret.Bits != 64 ||
		!strings.HasPrefix(jump, "return (") || !strings.HasSuffix(jump, ");") {
		return "", false
	}
	expr := jump[len("return ") : len(jump)-1]
	if isVoidPointerCType(t) {
		cast := "(uint64_t)(" + name + ")"
		inner := e.pointerBits(literal)
		if inner == literal || !strings.HasPrefix(expr, "("+cast+" & ") {
			return "", false
		}
		literal, expr = inner, strings.Replace(expr, cast, name, 1)
	} else if t.Kind != TypeUInt || t.Bits != 64 {
		return "", false
	}
	match := lowMaskCopy.FindStringSubmatch(expr)
	if match == nil || match[1] != name || !strings.HasPrefix(literal, "0x") || !strings.HasSuffix(literal, "ULL") {
		return "", false
	}
	n, err := strconv.ParseUint(literal[2:len(literal)-3], 16, 64)
	if err != nil {
		return "", false
	}
	mask, err := strconv.ParseUint(match[2], 16, 64)
	return "return 0x" + strconv.FormatUint(n&mask, 16) + "ULL;", err == nil
}

func (e *ssaEmitter) emitTransfer(edge blockTransfer) {
	for _, line := range edge.copies {
		e.writeStatement(e.pad() + line)
	}
	if edge.jump != "" {
		e.writeStatement(e.pad() + edge.jump)
	}
}

func (e *ssaEmitter) emitBranch(block *ssa.BasicBlock, op *ssa.If, arms [2][]*flowBlock, scope region) {
	v, ok := e.fn.GetValueById(op.Cond)
	if !ok || v == nil {
		e.writeStatement(e.pad() + "return 0;")
		return
	}
	var edges [2]blockTransfer
	var empty [2]bool
	for j, t := range []int64{op.False, op.True} {
		enter := scope
		if len(arms[j]) != 0 {
			enter.next = arms[j][0].id
		}
		edges[j] = e.planTransfer(block, t, enter)
		empty[j] = len(arms[j]) == 0 && len(edges[j].copies) == 0 && edges[j].jump == ""
	}
	// If one arm transfers immediately, leave the other arm at the
	// enclosing depth. Its assignments still run on that path alone.
	first := 1
	if empty[1] || (edges[0].jump != "" && edges[1].jump == "") {
		first = 0
	}
	start := e.body.Len()
	if empty[0] && empty[1] {
		e.writeStatement(e.pad() + "(void)(" + e.expression(v) + ");")
	} else {
		cond := e.branchCondition(v, first == 0)
		e.writeStatement(e.pad() + "if (" + cond + ") {")
	}
	e.flushLineNotes()
	e.markSource(start, e.body.Len(), op.GetId())
	if empty[0] && empty[1] {
		return
	}
	e.indent++
	e.emitTransfer(edges[first])
	e.emitRegion(arms[first], scope)
	e.indent--
	other := 1 - first
	if edges[first].jump != "" || empty[other] {
		e.writeStatement(e.pad() + "}")
		e.emitTransfer(edges[other])
		e.emitRegion(arms[other], scope)
		return
	}
	e.writeStatement(e.pad() + "} else {")
	e.indent++
	e.emitTransfer(edges[other])
	e.emitRegion(arms[other], scope)
	e.indent--
	e.writeStatement(e.pad() + "}")
}
