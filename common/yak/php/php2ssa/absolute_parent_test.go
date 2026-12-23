package php2ssa_test

import (
	"testing"

	"github.com/stretchr/testify/require"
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
