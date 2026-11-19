package ssadb

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A batch may contain the same offset twice: the compile-unit split resolves
// one instruction through the same editor more than once. The filter that
// removes those repeats lives for the batch only; identity beyond the batch is
// the UNIQUE index on ir_offsets, so the compile keeps no per-offset key.
func TestOffsetBatchDedupeKeepsDistinctRows(t *testing.T) {
	const file = "source-content-hash"
	row := func(value, start, end int64, variable string) *IrOffset {
		return &IrOffset{FileHash: file, ValueID: value, StartOffset: start, EndOffset: end, VariableName: variable}
	}
	duplicate := row(1, 10, 20, "")
	items := []*IrOffset{
		duplicate,
		row(1, 10, 20, ""),      // exact repeat: dropped
		row(1, 10, 20, "alias"), // same range, different variable: kept
		row(1, 11, 20, ""),      // different start: kept
		row(2, 10, 20, ""),      // different value: kept
	}
	out := dedupeOffsetBatch(items)
	require.Len(t, out, 4)
	require.Same(t, duplicate, out[0], "the first occurrence is the one that survives")
}
