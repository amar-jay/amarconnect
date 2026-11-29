package main

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"
)

func newCommand() *cli.Command {
	return &cli.Command{
		Name:  "connectd",
		Usage: "Run the connectd gRPC server over a Unix socket",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:  "socket",
				Value: "/tmp/connectd.sock",
				Usage: "Unix socket path",
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 0 {
				return fmt.Errorf("unexpected arguments: %v", cmd.Args().Slice())
			}
			if cmd.String("socket") == "" {
				return fmt.Errorf("--socket must not be empty")
			}
			return run(ctx, cmd.String("socket"))
		},
	}
}
