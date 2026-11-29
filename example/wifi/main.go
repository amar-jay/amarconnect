// Command wifi demonstrates querying state from a simulated Wi-Fi provider.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	connectv1 "amarconnect/api/connect/v1"
	"amarconnect/internal/cliapp"
	"github.com/urfave/cli/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type provider struct {
	connectv1.UnimplementedLocalServiceServer
	mu      sync.Mutex
	enabled bool
}

func (p *provider) Handle(_ context.Context, req *connectv1.ServiceRequest) (*connectv1.ServiceReply, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch req.GetOperation() {
	case "status":
	case "enable":
		p.enabled = true
	case "disable":
		p.enabled = false
	default:
		return nil, status.Error(codes.Unimplemented, "unknown Wi-Fi operation")
	}
	value := "disabled"
	if p.enabled {
		value = "enabled"
	}
	return &connectv1.ServiceReply{Payload: []byte(value)}, nil
}

func main() {
	os.Exit(cliapp.Run(&cli.Command{
		Name: "wifi",
		Commands: []*cli.Command{
			{Name: "serve", Flags: []cli.Flag{socketFlag("/tmp/amarconnect-wifi.sock")}, Action: serve},
			{Name: "status", Flags: []cli.Flag{socketFlag("/tmp/connectd.sock")}, Action: call},
			{Name: "enable", Flags: []cli.Flag{socketFlag("/tmp/connectd.sock")}, Action: call},
			{Name: "disable", Flags: []cli.Flag{socketFlag("/tmp/connectd.sock")}, Action: call},
		},
	}, os.Args))
}

func socketFlag(path string) cli.Flag {
	return &cli.StringFlag{Name: "socket", Value: path, Usage: "Unix socket path"}
}

func serve(ctx context.Context, cmd *cli.Command) error {
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: cmd.String("socket"), Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()
	server := grpc.NewServer()
	connectv1.RegisterLocalServiceServer(server, &provider{})
	stop := context.AfterFunc(ctx, server.Stop)
	defer stop()
	err = server.Serve(listener)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func call(ctx context.Context, cmd *cli.Command) error {
	conn, err := grpc.NewClient("unix://"+cmd.String("socket"), grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithDisableRetry())
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	reply, err := connectv1.NewConnectServiceClient(conn).Call(ctx, &connectv1.CallRequest{
		Service: "wifi",
		Request: &connectv1.ServiceRequest{Operation: cmd.Name},
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(cmd.Writer, string(reply.GetPayload()))
	return nil
}
