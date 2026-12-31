package php2ssa_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestPHPAbsoluteParentDoesNotBindLocalName(t *testing.T) {
	prog, err := ssaapi.Parse(`<?php
		namespace Local {
		class BaseEvent extends \Vendor\Events\Event {}
		class Event extends BaseEvent {}
		$e = new Event();
		}
	`, ssaapi.WithLanguage(ssaconfig.PHP))
	require.NoError(t, err)
	lib, _ := prog.Program.GetLibrary("Local")
	require.NotNil(t, lib)
	event := lib.GetBluePrint("Event")
	base := lib.GetBluePrint("BaseEvent")
	require.NotNil(t, event)
	require.NotNil(t, base)
	require.Same(t, base, event.GetSuperBlueprint())
	parent := base.GetSuperBlueprint()
	require.NotNil(t, parent)
	require.NotSame(t, event, parent)
	require.Equal(t, `Vendor\Events\Event`, parent.Name)
}

func TestPHPRepeatedUnresolvedAbsoluteStaticRefReusesShortBlueprint(t *testing.T) {
	prog, err := ssaapi.Parse(`<?php
	$path = $_GET["path"];
	$file = $_FILES["file"];
	\think\facade\Filesystem::init();
	$savename = \think\facade\Filesystem::disk('public')->putFile($path, $file);
	`, ssaapi.WithLanguage(ssaconfig.PHP))
	require.NoError(t, err)
	require.Nil(t, prog.Program.GetBluePrint(`think\facade\Filesystem`))

	sf, err := prog.SyntaxFlowWithError(`Filesystem as $obj
.disk as $method
.putFile(* #-> as $param)
`)
	require.NoError(t, err)
	require.NotZero(t, sf.GetValues("obj").Len())
	require.NotZero(t, sf.GetValues("method").Len())
	require.NotZero(t, sf.GetValues("param").Len())
}

func TestPHPDistinctUnresolvedAbsoluteClassesDoNotCollide(t *testing.T) {
	prog, err := ssaapi.Parse(`<?php
	class First extends \VendorA\Events\Event {}
	class Second extends \VendorB\Events\Event {}
	class Third extends \VendorB\Events\Event {}
	`, ssaapi.WithLanguage(ssaconfig.PHP))
	require.NoError(t, err)
	var first, second, third *ssa.Blueprint
	prog.Program.GetApplication().UpStream.ForEach(func(_ string, p *ssa.Program) bool {
		if p == nil {
			return true
		}
		if bp := p.GetBluePrint("First"); bp != nil {
			first = bp
			second = p.GetBluePrint("Second")
			third = p.GetBluePrint("Third")
			return false
		}
		return true
	})
	require.NotNil(t, first)
	require.NotNil(t, second)
	require.NotNil(t, third)
	firstParent := first.GetSuperBlueprint()
	secondParent := second.GetSuperBlueprint()
	thirdParent := third.GetSuperBlueprint()
	require.NotNil(t, firstParent)
	require.NotNil(t, secondParent)
	require.NotNil(t, thirdParent)
	require.NotSame(t, firstParent, secondParent)
	require.Equal(t, `VendorB\Events\Event`, secondParent.Name)
	require.Same(t, secondParent, thirdParent)
}
