package main

import (
	"context"
	"fmt"
	"github.com/urfave/cli/v3"
)

func generateCommand() *cli.Command {
	return &cli.Command{
		Name:  "generate",
		Usage: "Generate FlatBuffers and typed messaging Go bindings",
		Flags: []cli.Flag{&cli.StringFlag{Name: "config", Value: "project.toml"}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 0 {
				return fmt.Errorf("generate takes no arguments")
			}
			if err := generate(ctx, cmd.String("config"), cmd.IsSet("config")); err != nil {
				return err
			}
			return success(cmd, "Generated bindings for %s", cmd.String("config"))
		},
	}
}
