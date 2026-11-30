package main

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"
)

func newCommand() *cli.Command {
	return &cli.Command{
		Name:  "relayd",
		Usage: "Serve a DERP relay for Tailcat peers",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "config", Value: "relay.toml", TakesFile: true, Usage: "Path to the relay configuration"},
			&cli.BoolFlag{Name: "check-config", Usage: "Validate the configuration and credentials, then exit"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 0 {
				return fmt.Errorf("unexpected arguments: %v", cmd.Args().Slice())
			}
			cfg, err := loadConfig(cmd.String("config"))
			if err != nil {
				return err
			}
			if cmd.Bool("check-config") {
				_, err := fmt.Fprintln(cmd.Writer, "Configuration valid")
				return err
			}
			return serve(ctx, cfg, cmd.String("config"))
		},
		Commands: []*cli.Command{{
			Name:      "init-key",
			Usage:     "Create the relay's private DERP key and print its public key",
			ArgsUsage: "FILE",
			Action: func(_ context.Context, cmd *cli.Command) error {
				if cmd.Args().Len() != 1 {
					return fmt.Errorf("usage: relayd init-key FILE")
				}
				pub, err := createNodeKey(cmd.Args().First())
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(cmd.Writer, pub)
				return err
			},
		}},
	}
}
