// Command motion publishes or watches simulated stationary accelerometer readings.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"time"

	connectv1 "amarconnect/api/connect/v1"
	"amarconnect/internal/cliapp"
	"github.com/urfave/cli/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const topic = "motion.acceleration"

type reading struct {
	At           time.Time  `json:"at"`
	Acceleration [3]float64 `json:"acceleration_m_s2"`
}

func main() {
	os.Exit(cliapp.Run(&cli.Command{
		Name:  "motion",
		Flags: []cli.Flag{&cli.StringFlag{Name: "socket", Value: "/tmp/connectd.sock"}},
		Commands: []*cli.Command{
			{Name: "publish", Usage: "Simulate a stationary accelerometer", Action: run},
			{Name: "watch", Usage: "Print accelerometer readings", Action: run},
		},
	}, os.Args))
}

func run(ctx context.Context, cmd *cli.Command) error {
	conn, err := grpc.NewClient("unix://"+cmd.String("socket"), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	client := connectv1.NewConnectServiceClient(conn)
	if cmd.Name == "publish" {
		err = publish(ctx, client)
	} else {
		err = watch(ctx, cmd, client)
	}
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func publish(ctx context.Context, client connectv1.ConnectServiceClient) error {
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
			_, err = client.Publish(callCtx, &connectv1.Publication{Topic: topic, Payload: payload})
			cancel()
			if err != nil {
				return err
			}
		}
	}
}

func watch(ctx context.Context, cmd *cli.Command, client connectv1.ConnectServiceClient) error {
	stream, err := client.Subscribe(ctx, &connectv1.Topic{Name: topic})
	if err != nil {
		return err
	}
	for {
		sample, err := stream.Recv()
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.Writer, string(sample.GetPayload()))
	}
}
