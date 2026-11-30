// Command operatord displays the robot safety state through A's local broker.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"time"

	"github.com/amar-jay/amarconnect"
	"github.com/amar-jay/amarconnect/examples/a/gen/safety"
	"github.com/urfave/cli/v3"
)

func main() {
	os.Exit(amarconnect.RunCommand(&cli.Command{
		Name:  "operatord",
		Usage: "Read the remote robot safety state",
		Commands: []*cli.Command{
			{Name: "status", Usage: "Read one safety state snapshot", Action: showStatus},
			{Name: "watch", Usage: "Poll and display safety state", Action: watch},
		},
	}, os.Args))
}

func showStatus(ctx context.Context, cmd *cli.Command) error {
	sockets, err := amarconnect.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	status, err := SafetyStatus(ctx, sockets.Socket)
	if err != nil {
		return err
	}
	return json.NewEncoder(cmd.Writer).Encode(toJSON(status))
}

func watch(ctx context.Context, cmd *cli.Command) error {
	sockets, err := amarconnect.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	encoder := json.NewEncoder(cmd.Writer)
	for {
		status, err := SafetyStatus(ctx, sockets.Socket)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			slog.Warn("robot safety state unavailable", "error", err)
		} else if err := encoder.Encode(toJSON(status)); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func toJSON(value *safety.StatusT) any {
	return struct {
		EvaluatedAt time.Time `json:"evaluated_at"`
		Level       string    `json:"level"`
		Reason      string    `json:"reason"`
		WifiKnown   bool      `json:"wifi_available"`
		WifiEnabled bool      `json:"wifi_enabled"`
		AccelFresh  bool      `json:"acceleration_fresh"`
		AccelAt     int64     `json:"acceleration_at_unix_nanos"`
		AccelZ      float64   `json:"acceleration_z"`
		IMUFresh    bool      `json:"orientation_fresh"`
		IMUAt       int64     `json:"orientation_at_unix_nanos"`
		Roll        float64   `json:"roll_radians"`
		Pitch       float64   `json:"pitch_radians"`
		Yaw         float64   `json:"yaw_radians"`
	}{
		EvaluatedAt: time.Unix(0, value.EvaluatedAtUnixNanos).UTC(),
		Level:       value.Level.String(),
		Reason:      value.Reason,
		WifiKnown:   value.WifiAvailable,
		WifiEnabled: value.WifiEnabled,
		AccelFresh:  value.AccelerationFresh,
		AccelAt:     value.AccelerationAtUnixNanos,
		AccelZ:      value.AccelerationZ,
		IMUFresh:    value.OrientationFresh,
		IMUAt:       value.OrientationAtUnixNanos,
		Roll:        value.RollRadians,
		Pitch:       value.PitchRadians,
		Yaw:         value.YawRadians,
	}
}
