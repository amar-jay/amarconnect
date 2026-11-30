// Command quicmonitord reads device B's state through the QUIC peer transport.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/amar-jay/amarconnect"
	"github.com/urfave/cli/v3"
)

type status struct {
	WiFiEnabled       bool    `json:"wifi_enabled"`
	MotionAtUnixNanos int64   `json:"motion_at_unix_nanos"`
	AccelerationZ     float64 `json:"acceleration_z"`
}

func main() {
	os.Exit(amarconnect.RunCommand(&cli.Command{
		Name:  "quicmonitord",
		Usage: "Read device B's Wi-Fi and motion data over QUIC",
		Commands: []*cli.Command{
			{Name: "status", Usage: "Print one remote status sample", Action: run},
		},
	}, os.Args))
}

func run(ctx context.Context, cmd *cli.Command) error {
	sockets, err := amarconnect.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	wifi, err := WifiStatus(ctx, sockets.Socket)
	if err != nil {
		return fmt.Errorf("Wi-Fi status: %w", err)
	}
	motion, err := LatestMotion(ctx, sockets.Socket)
	if err != nil {
		return fmt.Errorf("latest motion sample: %w", err)
	}
	return json.NewEncoder(cmd.Writer).Encode(status{
		WiFiEnabled:       wifi.Enabled,
		MotionAtUnixNanos: motion.AtUnixNanos,
		AccelerationZ:     motion.ZMetersPerSecondSquared,
	})
}
