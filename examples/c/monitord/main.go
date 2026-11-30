// Command monitord polls a peer's Wi-Fi status and latest motion sample.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/amar-jay/amarconnect"
	"github.com/amar-jay/amarconnect/internal/cliapp"
	"github.com/urfave/cli/v3"
)

type status struct {
	WiFiEnabled       bool    `json:"wifi_enabled"`
	MotionAtUnixNanos int64   `json:"motion_at_unix_nanos"`
	AccelerationZ     float64 `json:"acceleration_z"`
}

func main() {
	os.Exit(cliapp.Run(&cli.Command{
		Name:  "monitord",
		Usage: "Monitor Wi-Fi and motion through the local broker",
		Commands: []*cli.Command{
			{Name: "status", Usage: "Print one status sample", Action: run},
			{Name: "watch", Usage: "Poll and print status every two seconds", Action: run},
		},
	}, os.Args))
}

func run(ctx context.Context, cmd *cli.Command) error {
	sockets, err := amarconnect.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(cmd.Writer)
	if cmd.Name == "status" {
		return report(ctx, sockets.Socket, encoder)
	}

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		err := report(ctx, sockets.Socket, encoder)
		if ctx.Err() != nil {
			return nil
		}
		switch amarconnect.CodeOf(err) {
		case amarconnect.ErrorCodeNone:
		case amarconnect.ErrorCodeUnavailable, amarconnect.ErrorCodeDeadlineExceeded,
			amarconnect.ErrorCodeNotFound, amarconnect.ErrorCodeResourceExhausted:
			slog.Warn("peer status temporarily unavailable", "error", err)
		default:
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
	return nil
}

func report(ctx context.Context, socket string, encoder *json.Encoder) error {
	wifi, err := WifiStatus(ctx, socket)
	if err != nil {
		return fmt.Errorf("Wi-Fi status: %w", err)
	}
	motion, err := LatestMotion(ctx, socket)
	if err != nil {
		return fmt.Errorf("latest motion sample: %w", err)
	}
	return encoder.Encode(status{
		WiFiEnabled:       wifi.Enabled,
		MotionAtUnixNanos: motion.AtUnixNanos,
		AccelerationZ:     motion.ZMetersPerSecondSquared,
	})
}
