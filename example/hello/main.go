// Command hello demonstrates local calls and subscriptions through connectd.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"time"

	connectv1 "amarconnect/api/connect/v1"
	"amarconnect/internal/cliapp"
	"github.com/urfave/cli/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type helloService struct {
	connectv1.UnimplementedLocalServiceServer
}

func (helloService) Handle(_ context.Context, req *connectv1.ServiceRequest) (*connectv1.ServiceReply, error) {
	if req.GetOperation() != "hello" {
		return nil, status.Error(codes.Unimplemented, "unknown operation")
	}
	return &connectv1.ServiceReply{Payload: fmt.Appendf(nil, "Hello, %s!", req.GetPayload())}, nil
}

func main() {
	os.Exit(cliapp.Run(&cli.Command{
		Name: "hello",
		Commands: []*cli.Command{
			{
				Name:   "serve",
				Flags:  []cli.Flag{&cli.StringFlag{Name: "socket", Value: "/tmp/amarconnect-hello.sock"}},
				Action: serve,
			},
			{
				Name:   "demo",
				Flags:  []cli.Flag{&cli.StringFlag{Name: "socket", Value: "/tmp/connectd.sock"}},
				Action: demo,
			},
		},
	}, os.Args))
}

func serve(ctx context.Context, cmd *cli.Command) error {
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: cmd.String("socket"), Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()
	server := grpc.NewServer()
	connectv1.RegisterLocalServiceServer(server, helloService{})
	stop := context.AfterFunc(ctx, server.Stop)
	defer stop()
	err = server.Serve(listener)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func demo(ctx context.Context, cmd *cli.Command) error {
	conn, err := grpc.NewClient("unix://"+cmd.String("socket"), grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithDisableRetry())
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	broker := connectv1.NewConnectServiceClient(conn)
	reply, err := broker.Call(ctx, &connectv1.CallRequest{
		Service: "hello",
		Request: &connectv1.ServiceRequest{Operation: "hello", Payload: []byte("robot")},
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.Writer, string(reply.GetPayload()))

	topic := &connectv1.Topic{Name: "hello.status"}
	if _, err := broker.Publish(ctx, &connectv1.Publication{Topic: topic.Name, Payload: []byte("ready")}); err != nil {
		return err
	}
	watch, err := broker.Subscribe(ctx, topic)
	if err != nil {
		return err
	}
	if err := printValue(cmd, "snapshot", watch.Recv); err != nil {
		return err
	}
	if _, err := broker.Publish(ctx, &connectv1.Publication{Topic: topic.Name, Payload: []byte("working")}); err != nil {
		return err
	}
	if err := printValue(cmd, "update", watch.Recv); err != nil {
		return err
	}
	latest, err := broker.GetLatest(ctx, topic)
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.Writer, "latest:", string(latest.GetPayload()))
	return nil
}

func printValue(cmd *cli.Command, label string, recv func() (*connectv1.Publication, error)) error {
	pub, err := recv()
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.Writer, label+":", string(pub.GetPayload()))
	return nil
}
