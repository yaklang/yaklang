package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssabudget"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestProgramEstimatedIRCountUsesLines(t *testing.T) {
	p := &Program{irProgram: &ssadb.IrProgram{
		LineCount: 1_000_000,
		Language:  ssaconfig.PHP,
	}}
	require.Equal(t,
		int64(float64(1_000_000)*ssabudget.Density(string(ssaconfig.PHP))),
		int64(p.EstimatedIRCount()),
	)

	require.Zero(t, (&Program{}).EstimatedIRCount())
	var nilProgram *Program
	require.Zero(t, nilProgram.EstimatedIRCount())
}

func TestProgramOverLayEstimatedIRCountImputesEachLayer(t *testing.T) {
	base := &Program{irProgram: &ssadb.IrProgram{
		LineCount: 1_000_000,
		Language:  ssaconfig.JAVA,
	}}
	diff := &Program{irProgram: &ssadb.IrProgram{
		LineCount: 2_000_000,
		Language:  ssaconfig.PHP,
	}}
	overlay := &ProgramOverLay{
		Base: base,
		Diff: []*ProgramLayer{{Program: diff}},
	}

	expected := int64(float64(1_000_000)*ssabudget.Density(string(ssaconfig.JAVA))) +
		int64(float64(2_000_000)*ssabudget.Density(string(ssaconfig.PHP)))
	require.Equal(t, expected, int64(overlay.EstimatedIRCount()))

	var nilOverlay *ProgramOverLay
	require.Zero(t, nilOverlay.EstimatedIRCount())
}
