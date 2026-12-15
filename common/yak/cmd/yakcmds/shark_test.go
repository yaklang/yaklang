package yakcmds

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/shark/sharkcli"
)

func TestSharkCommandRegistered(t *testing.T) {
	require.NotNil(t, SharkCommand)
	require.NotNil(t, SharkWorkerCommand)
	require.Equal(t, sharkcli.Command.Name, SharkCommand.Name)
	require.Equal(t, sharkcli.WorkerCommand.Name, SharkWorkerCommand.Name)
	require.True(t, SharkCommand.SkipFlagParsing)
	require.True(t, SharkWorkerCommand.SkipFlagParsing)
	require.True(t, SharkWorkerCommand.Hidden)
	for _, command := range TrafficUtilCommands {
		if command == SharkCommand {
			return
		}
	}
	t.Fatal("shark must be registered in Traffic Utils")
}
