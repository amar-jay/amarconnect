// Command hellod demonstrates local calls and subscriptions through connectd.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"amarconnect/api/frame"
	demotypes "amarconnect/example/gen/demo"
	"amarconnect/example/gen/device"
	"amarconnect/internal/cliapp"
	"amarconnect/internal/transport"
	flatbuffers "github.com/google/flatbuffers/go"
	"github.com/urfave/cli/v3"
)

func main() {
	os.Exit(cliapp.Run(&cli.Command{
		Name: "hellod",
		Commands: []*cli.Command{
			{Name: "serve", Flags: []cli.Flag{&cli.StringFlag{Name: "socket", Value: "/tmp/amarconnect-hellod.sock"}, &cli.StringFlag{Name: "broker", Value: "/tmp/connectd.sock", Usage: "connectd socket for downstream calls"}}, Action: serve},
			{Name: "status", Usage: "Read Wi-Fi and motion state through hellod", Flags: []cli.Flag{&cli.StringFlag{Name: "socket", Value: "/tmp/connectd.sock"}}, Action: status},
			{Name: "demo", Flags: []cli.Flag{&cli.StringFlag{Name: "socket", Value: "/tmp/connectd.sock"}}, Action: runDemo},
		},
	}, os.Args))
}

func serve(ctx context.Context, cmd *cli.Command) error {
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: cmd.String("socket"), Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()
	return transport.Serve(ctx, listener, func(ctx context.Context, req transport.Message, send func(transport.Message) error) error {
		if req.Kind != frame.KindHandle {
			return &transport.ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "expected a service request"}
		}
		switch req.Operation {
		case "hello":
			name, err := DecodeGreetingRequest(req)
			if err != nil {
				return err
			}
			return send(GreetingReply("Hello, " + name + "!"))
		case "status":
			return statusReply(ctx, cmd.String("broker"), send)
		default:
			return &transport.ReplyError{Code: frame.ErrorCodeUnsupported, Message: "unknown hello operation"}
		}
	})
}

func statusReply(ctx context.Context, broker string, send func(transport.Message) error) error {
	wifi, err := transport.Exchange(ctx, broker, transport.Message{Kind: frame.KindCall, Service: "wifi", Operation: "status"})
	if err != nil {
		return fmt.Errorf("Wi-Fi status: %w", err)
	}
	latest, err := transport.Exchange(ctx, broker, transport.Message{Kind: frame.KindLatest, Topic: motionTopic})
	if err != nil {
		return fmt.Errorf("latest motion sample: %w", err)
	}
	wifiState, err := DecodeWifiState(wifi)
	if err != nil {
		return err
	}
	motion, err := decodeMotion(latest.Payload)
	if err != nil {
		return err
	}
	b := flatbuffers.NewBuilder(64)
	device.StatusStart(b)
	device.StatusAddWifiEnabled(b, wifiState)
	device.StatusAddMotionAtUnixNanos(b, motion.At.UnixNano())
	device.StatusAddAccelerationX(b, motion.Acceleration[0])
	device.StatusAddAccelerationY(b, motion.Acceleration[1])
	device.StatusAddAccelerationZ(b, motion.Acceleration[2])
	b.FinishWithFileIdentifier(device.StatusEnd(b), []byte("DVST"))
	return send(transport.Message{Payload: b.FinishedBytes(), PayloadType: "DVST"})
}

func status(ctx context.Context, cmd *cli.Command) error {
	reply, err := transport.Exchange(ctx, cmd.String("socket"), transport.Message{Kind: frame.KindCall, Service: "hello", Operation: "status"})
	if err != nil {
		return err
	}
	return printStatus(cmd, reply)
}

func runDemo(ctx context.Context, cmd *cli.Command) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	socket := cmd.String("socket")
	request := GreetingRequest("robot")
	request.Kind, request.Service, request.Operation = frame.KindCall, "hello", "hello"
	reply, err := transport.Exchange(ctx, socket, request)
	if err != nil {
		return err
	}
	greeting, err := DecodeGreetingReply(reply)
	if err != nil {
		return err
	}

	fmt.Fprintln(cmd.Writer, greeting)

	const topic = "hello.status"
	publish := func(value demotypes.Stage) error {
		publication := Stage(value)
		publication.Kind, publication.Topic = frame.KindPublish, topic
		_, err := transport.Exchange(ctx, socket, publication)
		return err
	}
	if err := publish(demotypes.StageReady); err != nil {
		return err
	}
	stream, closeConn, err := transport.Open(ctx, socket, transport.Message{Kind: frame.KindSubscribe, Topic: topic})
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
	latest, err := transport.Exchange(ctx, socket, transport.Message{Kind: frame.KindLatest, Topic: topic})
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
	if msg.PayloadType != "DVST" || transport.ValidatePayloadType(msg.Payload, "DVST") != nil {
		return fmt.Errorf("expected a DVST status payload")
	}
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("malformed DVST status payload")
		}
	}()
	data := device.GetRootAsStatus(msg.Payload, 0)
	state := "disabled"
	if data.WifiEnabled() {
		state = "enabled"
	}
	return json.NewEncoder(cmd.Writer).Encode(struct {
		WiFi   string  `json:"wifi"`
		Motion Reading `json:"motion"`
	}{WiFi: state, Motion: Reading{
		At:           time.Unix(0, data.MotionAtUnixNanos()).UTC(),
		Acceleration: [3]float64{data.AccelerationX(), data.AccelerationY(), data.AccelerationZ()},
	}})
}
