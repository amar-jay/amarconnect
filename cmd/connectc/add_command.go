package main

import (
	"context"
	"fmt"
	"github.com/urfave/cli/v3"
	"path/filepath"
	"strings"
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
			if err := addDaemon(cmd.String("dir"), cmd.Args().First()); err != nil {
				return err
			}
			name := cmd.Args().First()
			if !strings.HasSuffix(name, "d") {
				name += "d"
			}
			return success(cmd, "Created daemon in %s", filepath.Join(cmd.String("dir"), name))
		},
	}
}
