package lowir2ssa

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type valueKeyCacheKey struct {
	id    core.ValueID
	depth uint8
}

const maxValueKeyLen = 256

func foldLongKey(s string) string {
	if len(s) <= maxValueKeyLen {
		return s
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return fmt.Sprintf("h:%016x", h.Sum64())
}

// valueKey builds a stable structural key for a value. Memory loads and stores
// use it to share one variable when they address the same constant, register or
// address expression.
func (c *converter) valueKey(id core.ValueID) string {
	// The root and sixteen nested operands fit on the active path. Each
	// recursive call extends its own prefix, so siblings can share a value.
	path := make([]core.ValueID, 0, 17)
	buf, _ := c.appendValueKey(make([]byte, 0, 64), id, path)
	return string(buf)
}

func (c *converter) appendValueKey(dst []byte, id core.ValueID, path []core.ValueID) ([]byte, bool) {
	if len(path) > 16 {
		return strconv.AppendUint(append(dst, 'v'), uint64(id), 10), false
	}
	if slices.Contains(path, id) {
		return strconv.AppendUint(append(dst, 'v'), uint64(id), 10), true
	}
	cacheKey := valueKeyCacheKey{id: id, depth: uint8(len(path))}
	if c.valueKeyMemo != nil {
		if cached, ok := c.valueKeyMemo[cacheKey]; ok {
			return append(dst, cached...), false
		}
	}
	instruction := c.defs.get(id)
	if instruction == nil {
		return strconv.AppendUint(append(dst, 'v'), uint64(id), 10), false
	}
	start := len(dst)
	path = append(path, id)
	ops := instruction.Operands
	cyclic := false
	switch instruction.Kind {
	case core.OpConstant:
		if len(ops) == 0 {
			return dst, false
		}
		dst = strconv.AppendUint(append(dst, "const:"...), literalUint64(ops[0].Literal), 16)
	case core.OpCopy:
		if len(ops) != 0 {
			dst, cyclic = c.appendValueKey(dst, ops[0].Value, path)
		}
	case core.OpAdd, core.OpSub:
		// A frame-relative slot can be computed as either base + offset or
		// base - offset. Keep the operator in the key for both forms.
		if len(ops) < 2 {
			break
		}
		if instruction.Kind == core.OpAdd {
			dst = append(dst, "add("...)
		} else {
			dst = append(dst, "sub("...)
		}
		var cyc bool
		dst, cyc = c.appendValueKey(dst, ops[0].Value, path)
		cyclic = cyclic || cyc
		dst, cyc = c.appendValueKey(append(dst, ','), ops[1].Value, path)
		cyclic = cyclic || cyc
		dst = append(dst, ')')
	case core.OpReadRegister:
		if len(ops) != 0 {
			dst = append(append(dst, "reg:"...), ops[0].Name...)
		}
	case core.OpIntrinsic:
		if len(ops) == 0 {
			break
		}
		dst = append(dst, "intrinsic:"...)
		dst = append(dst, ops[0].Name...)
		for _, operand := range ops[1:] {
			if operand.Kind == core.OperandValue {
				dst = append(dst, '(')
				var cyc bool
				dst, cyc = c.appendValueKey(dst, operand.Value, path)
				cyclic = cyclic || cyc
				dst = append(dst, ')')
			}
		}
	default:
		dst = strconv.AppendUint(append(dst, 'v'), uint64(id), 10)
	}
	if !cyclic {
		if len(dst)-start > maxValueKeyLen {
			h := fnv.New64a()
			_, _ = h.Write(dst[start:])
			dst = append(dst[:start], fmt.Sprintf("h:%016x", h.Sum64())...)
		}
		if c.valueKeyMemo == nil {
			c.valueKeyMemo = make(map[valueKeyCacheKey]string)
		}
		c.valueKeyMemo[cacheKey] = string(dst[start:])
	}
	return dst, cyclic
}
