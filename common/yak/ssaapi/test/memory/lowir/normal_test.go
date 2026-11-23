// Memory tests: normal LowIR memory use.

package lowir

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLowIRNormalAllocaLoadStore(t *testing.T) {
	program, meta := loadSample(t, "normal-alloca-load-store.lowir")
	require.Equal(t, "normal", meta.Kind)
	facts := programFacts(program, "alloca_slot")

	require.Empty(t, facts.Calls)
	require.True(t, facts.hasConst(16), "stack slot size must survive: %v", facts.Consts)
	require.True(t, facts.hasConst(17), "stored value must survive: %v", facts.Consts)
	require.Empty(t, facts.LoadMarkers, "store before load must resolve the value")
	require.Equal(t, 1, facts.Returns)
	// TODO(模型): the stack slot has no object identity or initialization
	// state. The resolved value proves the memory variable works, not that
	// the slot is an alloca object.
}

func TestLowIRNormalGEPArray(t *testing.T) {
	program, meta := loadSample(t, "normal-gep-array.lowir")
	require.Equal(t, "normal", meta.Kind)
	facts := programFacts(program, "gep_array")

	require.Equal(t, 1, facts.countCall("malloc"))
	require.Equal(t, 1, facts.countCall("free"))
	require.True(t, facts.hasConst(4), "element size must survive: %v", facts.Consts)
	require.True(t, facts.hasConst(12), "last element byte offset must survive: %v", facts.Consts)
	require.Equal(t, 2, facts.Adds)
	require.Empty(t, facts.LoadMarkers, "both stores must resolve their loads")
	// TODO(模型): 0 and 12 are plain byte offsets. No element type, no array
	// length and no in-bounds proof are attached to the address.
}

func TestLowIRNormalCallMemory(t *testing.T) {
	program, meta := loadSample(t, "normal-call-memory.lowir")
	require.Equal(t, "normal", meta.Kind)

	caller := programFacts(program, "main")
	require.True(t, caller.hasCallWithArgs("malloc", 1))
	require.True(t, caller.hasCallWithArgs("write_node", 1))
	require.True(t, caller.hasCallWithArgs("free", 1))
	require.Len(t, caller.LoadMarkers, 1, "the callee write is not visible in the caller")

	callee := programFacts(program, "write_node")
	require.True(t, callee.hasConst(8), "callee field offset missing: %v", callee.Consts)
	require.True(t, callee.hasConst(42), "callee stored value missing: %v", callee.Consts)
	// TODO(模型): the callee writes a separate memory variable. The caller's
	// load stays a load:unknown marker, so cross-function memory effects are
	// not modeled.
}

func TestLowIRNormalPhiLoad(t *testing.T) {
	program, meta := loadSample(t, "normal-phi-load.lowir")
	require.Equal(t, "normal", meta.Kind)
	facts := programFacts(program, "phi_load")

	require.True(t, facts.hasConst(1), "then-branch value must survive: %v", facts.Consts)
	require.True(t, facts.hasConst(2), "else-branch value must survive: %v", facts.Consts)
	require.Empty(t, facts.LoadMarkers)
	// TODO(模型): the merge block reads one memory variable, not a MemoryPhi.
	// The current converter returns a single branch value, so the merge does
	// not represent both predecessors.
}

func TestLowIRNormalAlias(t *testing.T) {
	program, meta := loadSample(t, "normal-alias.lowir")
	require.Equal(t, "normal", meta.Kind)
	facts := programFacts(program, "alias")

	require.True(t, facts.hasConst(33), "stored value must survive: %v", facts.Consts)
	require.Len(t, facts.LoadMarkers, 1, "p+0 is a different address key; the alias is not resolved")
	// TODO(模型): p and q are the same object, but the memory variable is
	// keyed by the add result. The load returns load:unknown instead of 33.
}

func TestLowIRNormalStringBuffer(t *testing.T) {
	program, meta := loadSample(t, "normal-string-buffer.lowir")
	require.Equal(t, "normal", meta.Kind)
	facts := programFacts(program, "buffers")

	require.True(t, facts.hasCallWithArgs("memset", 3))
	require.True(t, facts.hasCallWithArgs("memcpy", 3))
	require.True(t, facts.hasCallWithArgs("strcpy", 2))
	require.True(t, facts.hasConst(16), "destination capacity missing: %v", facts.Consts)
	require.True(t, facts.hasConst(6), "copy length missing: %v", facts.Consts)
	require.Len(t, facts.LoadMarkers, 1, "memcpy does not define the destination memory")
	// TODO(模型): memset/memcpy/strcpy have no memory effect summary. The
	// destination load stays unknown, so a size-match proof is not available.
}

func TestLowIRNormalNestedStruct(t *testing.T) {
	program, meta := loadSample(t, "normal-nested-struct.lowir")
	require.Equal(t, "normal", meta.Kind)
	facts := programFacts(program, "nested")

	require.True(t, facts.hasConst(4), "second field offset missing: %v", facts.Consts)
	require.True(t, facts.hasConst(8), "third field offset missing: %v", facts.Consts)
	require.True(t, facts.hasConst(12), "fourth field offset missing: %v", facts.Consts)
	require.Equal(t, 3, facts.Adds)
	require.Empty(t, facts.LoadMarkers, "the stored field value must resolve")
	// TODO(模型): the four fields are four byte offsets on one allocation.
	// The nested layout (two Point structs) is not recovered.
}
