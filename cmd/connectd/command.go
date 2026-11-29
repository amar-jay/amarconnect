package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/urfave/cli/v3"
)

func newCommand() *cli.Command {
	return &cli.Command{
		Name:  "connectd",
		Usage: "Run the connectd Unix socket server",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "config", Usage: "Path to a TOML configuration file"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 0 {
				return fmt.Errorf("unexpected arguments: %v", cmd.Args().Slice())
			}
			if cmd.IsSet("config") && cmd.String("config") == "" {
				return fmt.Errorf("--config must not be empty")
			}
			cfg, err := loadConfig(cmd.String("config"))
			if err != nil {
				return err
			}
			return run(ctx, cfg, filepath.Dir(cmd.String("config")))
		},
	}
}
