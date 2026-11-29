package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"amarconnect/internal/messaging"
	"github.com/urfave/cli/v3"
)

func newCommand() *cli.Command {
	return &cli.Command{
		Name:  "connectd",
		Usage: "Run the connectd Unix socket server",
		Flags: []cli.Flag{
			&cli.IntFlag{Name: "publish-rate", Value: 4 << 20, Usage: "Broker publication ingress in bytes per second"},
			&cli.IntFlag{Name: "fanout-rate", Value: 4 << 20, Usage: "Aggregate subscription output in bytes per second"},
			&cli.IntFlag{Name: "subscriber-rate", Value: 1 << 20, Usage: "Output per subscription in bytes per second"},
			&cli.IntFlag{Name: "pubsub-burst", Value: 128 << 10, Usage: "Burst capacity per pub/sub budget in bytes"},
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
			limits := messaging.Limits{
				Ingress: cmd.Int("publish-rate"), Fanout: cmd.Int("fanout-rate"),
				Subscriber: cmd.Int("subscriber-rate"), Burst: cmd.Int("pubsub-burst"),
			}
			if limits.Ingress <= 0 || limits.Fanout <= 0 || limits.Subscriber <= 0 || limits.Burst < 66*1024 {
				return fmt.Errorf("pub/sub rates must be positive and burst must be at least 67584 bytes")
			}
			return run(ctx, cmd.String("socket"), routes, limits)
		},
	}
}
