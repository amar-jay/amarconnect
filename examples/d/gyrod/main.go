// Command gyrod publishes simulated angular-velocity samples.
package main

import (
	"context"
	"math"
	"os"
	"time"

	"github.com/amar-jay/amarconnect"
	"github.com/amar-jay/amarconnect/examples/d/gen/sensors"
	"github.com/urfave/cli/v3"
)

func main() {
	os.Exit(amarconnect.RunCommand(&cli.Command{
		Name: "gyrod",
		Commands: []*cli.Command{
			{Name: "publish", Usage: "Publish simulated gyro readings", Action: publish},
		},
	}, os.Args))
}

func publish(ctx context.Context, _ *cli.Command) error {
	sockets, err := amarconnect.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	started := time.Now()
	for {
		select {
		case <-ctx.Done():
			return nil
		case at := <-ticker.C:
			seconds := at.Sub(started).Seconds()
			sample := &sensors.AngularVelocityT{
				AtUnixNanos:       at.UnixNano(),
				XRadiansPerSecond: 0.08 * math.Sin(seconds*0.4),
				YRadiansPerSecond: 0.06 * math.Cos(seconds*0.3),
				ZRadiansPerSecond: 0.12,
			}
			callCtx, cancel := context.WithTimeout(ctx, time.Second)
			err := PublishGyro(callCtx, sockets.Socket, sample)
			cancel()
			if err != nil && amarconnect.CodeOf(err) != amarconnect.ErrorCodeUnavailable &&
				amarconnect.CodeOf(err) != amarconnect.ErrorCodeDeadlineExceeded &&
				amarconnect.CodeOf(err) != amarconnect.ErrorCodeRateLimited {
				return err
			}
		}
	}
}
