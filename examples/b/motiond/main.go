// Command motiond publishes or watches simulated stationary accelerometer readings.
package main

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"os"
	"time"

	transport "github.com/amar-jay/amarconnect"
	"github.com/amar-jay/amarconnect/examples/b/gen/motion"
	"github.com/urfave/cli/v3"
)

func main() {
	os.Exit(transport.RunCommand(&cli.Command{
		Name: "motiond",
		Commands: []*cli.Command{
			{Name: "publish", Usage: "Simulate a stationary accelerometer", Action: run},
			{Name: "watch", Usage: "Print accelerometer readings", Action: run},
			{Name: "latest", Usage: "Read the latest local accelerometer sample", Action: run},
		},
	}, os.Args))
}

func run(ctx context.Context, cmd *cli.Command) error {
	sockets, err := transport.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	if cmd.Name == "publish" {
		err = publish(ctx, sockets.Socket)
	} else if cmd.Name == "latest" {
		var sample *motion.AccelerationT
		sample, err = LatestMotion(ctx, sockets.Socket)
		if err == nil {
			err = json.NewEncoder(cmd.Writer).Encode(sample)
		}
	} else {
		err = watch(ctx, cmd, sockets.Socket)
	}
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func publish(ctx context.Context, socket string) error {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case at := <-ticker.C:
			// A stationary sensor with its Z axis up measures gravity plus noise.
			noise := func() float64 { return rand.NormFloat64() * 0.03 }
			sample := motion.AccelerationT{AtUnixNanos: at.UnixNano(), XMetersPerSecondSquared: noise(), YMetersPerSecondSquared: noise(), ZMetersPerSecondSquared: 9.81 + noise()}
			callCtx, cancel := context.WithTimeout(ctx, time.Second)
			err := PublishMotion(callCtx, socket, &sample)
			cancel()
			if err != nil && transport.CodeOf(err) != transport.ErrorCodeUnavailable && transport.CodeOf(err) != transport.ErrorCodeDeadlineExceeded && transport.CodeOf(err) != transport.ErrorCodeRateLimited {
				return err
			}
		}
	}
}

func watch(ctx context.Context, cmd *cli.Command, socket string) error {
	return transport.RetryUnavailable(ctx, func(progress func()) error {
		receive, closeConn, err := SubscribeMotion(ctx, socket)
		if err != nil {
			return err
		}
		defer closeConn()
		for {
			value, err := receive()
			if err != nil {
				return err
			}
			progress()
			if err := json.NewEncoder(cmd.Writer).Encode(value); err != nil {
				return err
			}
		}
	})
}
