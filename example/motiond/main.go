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
	"amarconnect/example/gen/motion"
	"amarconnect/internal/cliapp"
	"amarconnect/internal/transport"
	flatbuffers "github.com/google/flatbuffers/go"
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
			callCtx, cancel := context.WithTimeout(ctx, time.Second)
			_, err := transport.Exchange(callCtx, socket, transport.Message{Kind: frame.KindPublish, Topic: topic, Payload: sample.encode()})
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
			value, err := decodeReading(sample.Payload)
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

func (r reading) encode() []byte {
	b := flatbuffers.NewBuilder(64)
	motion.AccelerationStart(b)
	motion.AccelerationAddAtUnixNanos(b, r.At.UnixNano())
	motion.AccelerationAddXMetersPerSecondSquared(b, r.Acceleration[0])
	motion.AccelerationAddYMetersPerSecondSquared(b, r.Acceleration[1])
	motion.AccelerationAddZMetersPerSecondSquared(b, r.Acceleration[2])
	b.FinishWithFileIdentifier(motion.AccelerationEnd(b), []byte("ACCL"))
	return b.FinishedBytes()
}

func decodeReading(payload []byte) (value reading, err error) {
	if len(payload) < 8 || !motion.AccelerationBufferHasIdentifier(payload) {
		return reading{}, fmt.Errorf("expected an ACCL motion payload")
	}
	defer func() {
		if recover() != nil {
			value, err = reading{}, fmt.Errorf("malformed motion payload")
		}
	}()
	sample := motion.GetRootAsAcceleration(payload, 0)
	return reading{
		At:           time.Unix(0, sample.AtUnixNanos()).UTC(),
		Acceleration: [3]float64{sample.XMetersPerSecondSquared(), sample.YMetersPerSecondSquared(), sample.ZMetersPerSecondSquared()},
	}, nil
}
