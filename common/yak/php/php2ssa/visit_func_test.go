package php2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestRecoveredPHPDeclarationsWithoutNames(t *testing.T) {
	prog := ssa.NewProgram(nil, ssa.ProgramCacheMemory, ssa.Application, nil, "test", 0)
	b := &builder{FunctionBuilder: prog.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))}
	b.SetEditor(prog.CreateEditor([]byte("<?php unset($item->function);"), "example.php"))
	b.SetEmptyRange()
	before := len(prog.GetErrors())
	b.VisitFunctionDeclaration(phpparser.NewEmptyFunctionDeclarationContext())
	require.Nil(t, prog.GetExportValue(""))
	require.Len(t, prog.GetErrors(), before+1)
	method := phpparser.NewFunctionContext(nil, phpparser.NewEmptyClassStatementContext())
	b.VisitClassStatement(method, ssa.NewBlueprint("Example"))
	require.Len(t, prog.GetErrors(), before+2)
}
