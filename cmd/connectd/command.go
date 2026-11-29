package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/urfave/cli/v3"
)

func newCommand() *cli.Command {
	return &cli.Command{
		Name:  "connectd",
		Usage: "Run the connectd gRPC server over a Unix socket",
		Flags: []cli.Flag{
			&cli.StringSliceFlag{Name: "service", Usage: "Local service route NAME=/absolute/socket (repeatable)"},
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
			routes := make(map[string]string)
			for _, route := range cmd.StringSlice("service") {
				name, path, ok := strings.Cut(route, "=")
				if !ok || name == "" || !filepath.IsAbs(path) {
					return fmt.Errorf("invalid --service %q, expected NAME=/absolute/socket", route)
				}
				if _, exists := routes[name]; exists {
					return fmt.Errorf("duplicate service %q", name)
				}
				routes[name] = path
			}
			return run(ctx, cmd.String("socket"), routes)
		},
	}
}
