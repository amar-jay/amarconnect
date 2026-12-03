package main

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"
)

func addCommand() *cli.Command {
	return &cli.Command{
		Name:  "add",
		Usage: "Add components to an Amarconnect project",
		Commands: []*cli.Command{
			addDaemonCommand(),
		},
	}
}

func addDaemonCommand() *cli.Command {
	return &cli.Command{
		Name:      "daemon",
		Usage:     "Add a signal-aware daemon starter",
		ArgsUsage: "NAME",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "dir", Value: ".", Usage: "Amarconnect project directory", TakesFile: true},
		},
		Action: func(_ context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 1 {
				return fmt.Errorf("usage: connectc add daemon [--dir PATH] NAME")
			}
			daemonDir, err := addDaemon(cmd.String("dir"), cmd.Args().First())
			if err != nil {
				return err
			}
			return success(cmd, "Created daemon in %s", daemonDir)
		},
	}
}
