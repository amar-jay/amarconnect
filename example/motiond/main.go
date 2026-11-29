// Command motiond publishes or watches simulated stationary accelerometer readings.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"time"

	"amarconnect/api/frame"
	"amarconnect/internal/cliapp"
	"amarconnect/internal/transport"
	"github.com/urfave/cli/v3"
)

const topic = "motion.acceleration"

type reading struct {
	At           time.Time  `json:"at"`
	Acceleration [3]float64 `json:"acceleration_m_s2"`
}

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
			sample := reading{At: at.UTC(), Acceleration: [3]float64{noise(), noise(), 9.81 + noise()}}
			payload, err := json.Marshal(sample)
			if err != nil {
				return err
			}
			callCtx, cancel := context.WithTimeout(ctx, time.Second)
			_, err = transport.Exchange(callCtx, socket, transport.Message{Kind: frame.KindPublish, Topic: topic, Payload: payload})
			cancel()
			if err != nil && transport.ErrorCode(err) != frame.ErrorCodeUnavailable && transport.ErrorCode(err) != frame.ErrorCodeDeadlineExceeded && transport.ErrorCode(err) != frame.ErrorCodeRateLimited {
				return err
			}
		}
	}
}

func watch(ctx context.Context, cmd *cli.Command) error {
	return transport.RetryUnavailable(ctx, func(progress func()) error {
		stream, closeConn, err := transport.Open(ctx, cmd.String("socket"), transport.Message{Kind: frame.KindSubscribe, Topic: topic})
		if err != nil {
			return err
		}
		defer closeConn()
		for {
			sample, err := transport.Reply(stream)
			if err != nil {
				return err
			}
			progress()
			fmt.Fprintln(cmd.Writer, string(sample.Payload))
		}
	})
}
