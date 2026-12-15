package yakcmds

import (
	urfave "github.com/urfave/cli"
	"github.com/yaklang/shark/sharkcli"
	cli "github.com/yaklang/yaklang/common/urfavecli"
)

func runSharkCommand(args []string) error {
	c := sharkcli.Command
	app := urfave.NewApp()
	app.Name = c.Name
	app.Usage = c.Usage
	app.UsageText = c.UsageText
	app.HideVersion = true
	app.Flags = c.Flags
	app.Action = c.Action
	return app.Run(append([]string{c.Name}, args...))
}

func runSharkWorkerCommand(args []string) error {
	c := sharkcli.WorkerCommand
	app := urfave.NewApp()
	app.Name = c.Name
	app.Usage = c.Usage
	app.HideVersion = true
	app.Flags = c.Flags
	app.Action = c.Action
	return app.Run(append([]string{c.Name}, args...))
}

var SharkCommand = &cli.Command{
	Name:            sharkcli.Command.Name,
	Usage:           sharkcli.Command.Usage,
	UsageText:       sharkcli.Command.UsageText,
	SkipFlagParsing: true,
	Action: func(c *cli.Context) error {
		return runSharkCommand(c.Args())
	},
}

var SharkWorkerCommand = &cli.Command{
	Name:            sharkcli.WorkerCommand.Name,
	Hidden:          sharkcli.WorkerCommand.Hidden,
	SkipFlagParsing: true,
	Action: func(c *cli.Context) error {
		return runSharkWorkerCommand(c.Args())
	},
}

func init() {
	TrafficUtilCommands = append(TrafficUtilCommands, SharkCommand)
}
