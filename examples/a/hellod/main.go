// Command hellod demonstrates local calls and subscriptions through connectd.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	transport "amarconnect"
	demotypes "amarconnect/examples/a/gen/demo"
	"amarconnect/examples/a/gen/device"
	"amarconnect/internal/cliapp"
	flatbuffers "github.com/google/flatbuffers/go"
	"github.com/urfave/cli/v3"
)

func main() {
	os.Exit(cliapp.Run(&cli.Command{
		Name: "hellod",
		Commands: []*cli.Command{
			{Name: "serve", Flags: []cli.Flag{&cli.StringFlag{Name: "config", Value: "project.toml"}, &cli.StringFlag{Name: "socket", Usage: "Override the hello service socket"}, &cli.StringFlag{Name: "broker", Usage: "Override the broker socket for downstream calls"}}, Action: serve},
			{Name: "status", Usage: "Read Wi-Fi and motion state through hellod", Flags: []cli.Flag{&cli.StringFlag{Name: "socket", Value: "/tmp/amarconnect-a.sock"}}, Action: status},
			{Name: "demo", Flags: []cli.Flag{&cli.StringFlag{Name: "socket", Value: "/tmp/amarconnect-a.sock"}}, Action: runDemo},
		},
	}, os.Args))
}

func serve(ctx context.Context, cmd *cli.Command) error {
	options := transport.UnixServeOptions{
		ConfigPath: cmd.String("config"), ServiceSocket: cmd.String("socket"), BrokerSocket: cmd.String("broker"),
	}
	return transport.ServeUnixConfigured(ctx, "hello", options, func(ctx context.Context, sockets transport.ProjectSockets) transport.RequestHandler {
		return func(ctx context.Context, req transport.Message, send func(transport.Message) error) error {
			if req.Kind != transport.KindHandle {
				return &transport.ReplyError{Code: transport.ErrorCodeInvalidArgument, Message: "expected a service request"}
			}
			switch req.Operation {
			case operationGreet:
				return HandleGreet(ctx, req, send, func(_ context.Context, request *demotypes.GreetingRequestT) (*demotypes.GreetingReplyT, error) {
					return &demotypes.GreetingReplyT{Greeting: "Hello, " + request.Name + "!"}, nil
				})
			case "status":
				return statusReply(ctx, sockets.Socket, send)
			default:
				return &transport.ReplyError{Code: transport.ErrorCodeUnsupported, Message: "unknown hello operation"}
			}
		}
	})
}

func statusReply(ctx context.Context, broker string, send func(transport.Message) error) error {
	wifi, err := WifiStatus(ctx, broker)
	if err != nil {
		return fmt.Errorf("Wi-Fi status: %w", err)
	}
	motion, err := LatestMotion(ctx, broker)
	if err != nil {
		return fmt.Errorf("latest motion sample: %w", err)
	}
	b := flatbuffers.NewBuilder(64)
	status := &device.StatusT{
		WifiEnabled:       wifi.Enabled,
		MotionAtUnixNanos: motion.AtUnixNanos,
		AccelerationX:     motion.XMetersPerSecondSquared,
		AccelerationY:     motion.YMetersPerSecondSquared,
		AccelerationZ:     motion.ZMetersPerSecondSquared,
	}
	device.FinishStatusBuffer(b, status.Pack(b))
	return send(transport.Message{Payload: b.FinishedBytes(), PayloadType: device.StatusIdentifier})
}

func status(ctx context.Context, cmd *cli.Command) error {
	reply, err := transport.Exchange(ctx, cmd.String("socket"), transport.Message{Kind: transport.KindCall, Service: "hello", Operation: "status"})
	if err != nil {
		return err
	}
	return printStatus(cmd, reply)
}

func runDemo(ctx context.Context, cmd *cli.Command) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	socket := cmd.String("socket")
	greeting, err := Greet(ctx, socket, &demotypes.GreetingRequestT{Name: "robot"})
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.Writer, greeting.Greeting)

	const topic = "hello.status"
	publish := func(value demotypes.Stage) error {
		publication := Stage(value)
		publication.Kind, publication.Topic = transport.KindPublish, topic
		_, err := transport.Exchange(ctx, socket, publication)
		return err
	}
	if err := publish(demotypes.StageReady); err != nil {
		return err
	}
	stream, closeConn, err := transport.Open(ctx, socket, transport.Message{Kind: transport.KindSubscribe, Topic: topic})
	if err != nil {
		return err
	}
	defer closeConn()
	snapshot, err := transport.Reply(stream)
	if err != nil {
		return err
	}
	if err := printStage(cmd, "snapshot: ", snapshot); err != nil {
		return err
	}
	if err := publish(demotypes.StageWorking); err != nil {
		return err
	}
	update, err := transport.Reply(stream)
	if err != nil {
		return err
	}
	if err := printStage(cmd, "update: ", update); err != nil {
		return err
	}
	latest, err := transport.Exchange(ctx, socket, transport.Message{Kind: transport.KindLatest, Topic: topic})
	if err != nil {
		return err
	}
	if err := printStage(cmd, "latest: ", latest); err != nil {
		return err
	}
	return nil
}

func printStage(cmd *cli.Command, prefix string, msg transport.Message) error {
	value, err := DecodeStage(msg)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.Writer, prefix+strings.ToLower(value.String()))
	return err
}

func printStatus(cmd *cli.Command, msg transport.Message) (err error) {
	if msg.PayloadType != device.StatusIdentifier || transport.ValidatePayloadType(msg.Payload, device.StatusIdentifier) != nil {
		return fmt.Errorf("expected a DVST status payload")
	}
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("malformed DVST status payload")
		}
	}()
	return json.NewEncoder(cmd.Writer).Encode(device.GetRootAsStatus(msg.Payload, 0).UnPack())
}
