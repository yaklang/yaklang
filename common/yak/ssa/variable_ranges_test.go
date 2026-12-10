package ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/utils/omap"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// The batch barrier drops interned variable ranges so the registry does not pin
// every parsed editor for the whole compile. Clearing must reach the libraries
// too: their editors are the ones the application keeps referencing.
func TestClearVariableRangesDropsProgramAndLibraryEditors(t *testing.T) {
	prog := newSplitWriteProgram(t)
	lib := NewProgram(&ssaconfig.Config{}, ProgramCacheMemory, Library, filesys.NewVirtualFs(), "lib", 1)
	prog.UpStream = omap.NewOrderedMap[string, *Program](map[string]*Program{})
	prog.UpStream.Set("lib", lib)

	editor := memedit.NewMemEditor("var target = 1")
	rng := memedit.NewRangeFromOffsets(editor, 0, 3)
	for _, p := range []*Program{prog, lib} {
		p.initConcurrentMaps()
		p.variableRanges.Set(editor, utils.NewSafeMapWithKey[variableRangePosition, *memedit.Range]())
	}
	require.Equal(t, 2, prog.ClearVariableRanges())
	require.Zero(t, prog.variableRanges.Count())
	require.Zero(t, lib.variableRanges.Count())
	require.Zero(t, prog.ClearVariableRanges(), "a second clear has nothing left to drop")
	require.NotNil(t, rng)
}
