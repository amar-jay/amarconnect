// Command hellod demonstrates local calls and subscriptions through connectd.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"time"

	"amarconnect/api/frame"
	"amarconnect/internal/cliapp"
	"amarconnect/internal/transport"
	"github.com/urfave/cli/v3"
)

func main() {
	os.Exit(cliapp.Run(&cli.Command{
		Name: "hellod",
		Commands: []*cli.Command{
			{Name: "serve", Flags: []cli.Flag{&cli.StringFlag{Name: "socket", Value: "/tmp/amarconnect-hellod.sock"}}, Action: serve},
			{Name: "demo", Flags: []cli.Flag{&cli.StringFlag{Name: "socket", Value: "/tmp/connectd.sock"}}, Action: demo},
		},
	}, os.Args))
}

func serve(ctx context.Context, cmd *cli.Command) error {
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: cmd.String("socket"), Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()
	return transport.Serve(ctx, listener, func(_ context.Context, req transport.Message, send func(transport.Message) error) error {
		if req.Kind != frame.KindHandle || req.Operation != "hello" {
			return fmt.Errorf("unknown operation")
		}
		return send(transport.Message{Payload: fmt.Appendf(nil, "Hello, %s!", req.Payload)})
	})
}

func demo(ctx context.Context, cmd *cli.Command) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	socket := cmd.String("socket")
	reply, err := transport.Exchange(ctx, socket, transport.Message{Kind: frame.KindCall, Service: "hello", Operation: "hello", Payload: []byte("robot")})
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.Writer, string(reply.Payload))

	const topic = "hello.status"
	publish := func(value string) error {
		_, err := transport.Exchange(ctx, socket, transport.Message{Kind: frame.KindPublish, Topic: topic, Payload: []byte(value)})
		return err
	}
	if err := publish("ready"); err != nil {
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
	fmt.Fprintln(cmd.Writer, "snapshot:", string(snapshot.Payload))
	if err := publish("working"); err != nil {
		return err
	}
	update, err := transport.Reply(stream)
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.Writer, "update:", string(update.Payload))
	latest, err := transport.Exchange(ctx, socket, transport.Message{Kind: frame.KindLatest, Topic: topic})
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.Writer, "latest:", string(latest.Payload))
	return nil
}
