package yakcmds

import "github.com/yaklang/shark/sharkcli"

var SharkCommand = sharkcli.Command
var SharkWorkerCommand = sharkcli.WorkerCommand

func init() {
	TrafficUtilCommands = append(TrafficUtilCommands, SharkCommand)
}
