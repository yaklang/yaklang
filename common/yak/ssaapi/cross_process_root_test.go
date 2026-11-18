package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCrossProcessMissingFrameIsNotAnActiveIntraProcess(t *testing.T) {
	manager := newAnalysisManager()
	manager.crossProcessStack.Push(crossProcessMissingKey)
	intra, ok := manager.getCurrentIntraProcess()
	require.False(t, ok)
	require.Nil(t, intra)
}

func TestCrossProcessRollbackKeepsRootActive(t *testing.T) {
	manager := newAnalysisManager()
	root, ok := manager.getCurrentIntraProcess()
	require.True(t, ok)
	restore := manager.rollbackCrossProcess()
	current, ok := manager.getCurrentIntraProcess()
	require.True(t, ok, "root analysis must stay available during rollback")
	require.Same(t, root, current)
	restore()
	require.Equal(t, 1, manager.crossProcessStack.Len())
}

func TestCrossProcessRollbackRestoresNestedFrame(t *testing.T) {
	manager := newAnalysisManager()
	inner := newIntraProcess()
	frame := calcCrossProcessKey(nil, nil)
	frame.from, frame.to = 11, 12
	manager.crossProcessStack.Push(frame)
	manager.crossProcessMap[frame] = inner
	restore := manager.rollbackCrossProcess()
	require.Equal(t, crossProcessRootKey, manager.crossProcessStack.Peek())
	_, ok := manager.getCurrentIntraProcess()
	require.True(t, ok)
	restore()
	current, ok := manager.getCurrentIntraProcess()
	require.True(t, ok)
	require.Same(t, inner, current)
}
