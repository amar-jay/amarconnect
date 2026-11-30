// Command alertd watches the locally published safety state and reports
// degraded or alert conditions.
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/amar-jay/amarconnect"
	"github.com/amar-jay/amarconnect/examples/c/gen/safety"
	"github.com/urfave/cli/v3"
)

func main() {
	os.Exit(amarconnect.RunCommand(&cli.Command{
		Name:  "alertd",
		Usage: "Report changes in the local robot safety state",
		Commands: []*cli.Command{
			{Name: "watch", Usage: "Watch safety state and staleness", Action: watch},
		},
	}, os.Args))
}

func watch(ctx context.Context, _ *cli.Command) error {
	sockets, err := amarconnect.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	var previous safety.Level
	var previousReason string
	err = WatchSafetyStatusState(ctx, sockets.Socket, 3*time.Second,
		func(value *safety.StatusT, update amarconnect.StateUpdate) error {
			if update.Stale {
				slog.Warn("safety state is stale")
				return nil
			}
			if update.Resync || value.Level != previous || value.Reason != previousReason {
				switch value.Level {
				case safety.LevelAlert:
					slog.Error("robot safety alert", "reason", value.Reason)
				case safety.LevelDegraded:
					slog.Warn("robot health degraded", "reason", value.Reason)
				default:
					slog.Info("robot health", "level", value.Level.String(), "reason", value.Reason)
				}
				previous, previousReason = value.Level, value.Reason
			}
			return nil
		})
	if ctx.Err() != nil {
		return nil
	}
	return err
}
