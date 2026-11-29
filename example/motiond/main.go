// Command motiond publishes or watches simulated stationary accelerometer readings.
package main

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"os"
	"time"

	"amarconnect/api/frame"
	"amarconnect/example/gen/motion"
	"amarconnect/internal/cliapp"
	"amarconnect/internal/transport"
	"github.com/urfave/cli/v3"
)

func main() {
	os.Exit(cliapp.Run(&cli.Command{
		Name:  "motiond",
		Flags: []cli.Flag{&cli.StringFlag{Name: "socket", Value: "/tmp/connectd.sock"}},
		Commands: []*cli.Command{
			{Name: "publish", Usage: "Simulate a stationary accelerometer", Action: run},
			{Name: "watch", Usage: "Print accelerometer readings", Action: run},
		},
	}, os.Args))
}

func run(ctx context.Context, cmd *cli.Command) error {
	var err error
	if cmd.Name == "publish" {
		err = publish(ctx, cmd.String("socket"))
	} else {
		err = watch(ctx, cmd)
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
			_, err := transport.Exchange(callCtx, socket, transport.Message{Kind: frame.KindPublish, Topic: motionTopic, Payload: encodeMotion(&sample), PayloadType: motionType})
			cancel()
			if err != nil && transport.ErrorCode(err) != frame.ErrorCodeUnavailable && transport.ErrorCode(err) != frame.ErrorCodeDeadlineExceeded && transport.ErrorCode(err) != frame.ErrorCodeRateLimited {
				return err
			}
		}
	}
}

func watch(ctx context.Context, cmd *cli.Command) error {
	return transport.RetryUnavailable(ctx, func(progress func()) error {
		stream, closeConn, err := transport.Open(ctx, cmd.String("socket"), transport.Message{Kind: frame.KindSubscribe, Topic: motionTopic})
		if err != nil {
			return err
		}
		defer closeConn()
		for {
			sample, err := transport.Reply(stream)
			if err != nil {
				return err
			}
			value, err := decodeMotion(sample.Payload)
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
