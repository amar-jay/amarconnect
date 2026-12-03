package main

import (
	"context"
	"fmt"
	"github.com/urfave/cli/v3"
)

func validateCommand() *cli.Command {
	return &cli.Command{
		Name:  "validate",
		Usage: "Validate project configuration, generated bindings, and toolchain",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "config", Value: "project.toml", Usage: "Path to project configuration", TakesFile: true},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 0 {
				return fmt.Errorf("validate takes no arguments")
			}
			if cmd.String("config") == "" {
				return fmt.Errorf("--config must not be empty")
			}
			if err := validateProject(ctx, cmd.String("config")); err != nil {
				return err
			}
			return success(cmd, "Project valid")
		},
	}
}
