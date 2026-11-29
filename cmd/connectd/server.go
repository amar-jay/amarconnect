package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"time"

	connectv1 "amarconnect/api/connect/v1"

	"google.golang.org/grpc"
)

type connectServer struct {
	connectv1.UnimplementedConnectServiceServer
}

func (connectServer) Hello(_ context.Context, req *connectv1.HelloRequest) (*connectv1.HelloResponse, error) {
	name := req.GetName()
	if name == "" {
		name = "world"
	}
	return &connectv1.HelloResponse{Message: "Hello, " + name + "!"}, nil
}

func run(ctx context.Context, path string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return fmt.Errorf("listen on %s: %w", path, err)
	}
	defer listener.Close() // Also removes the socket created by ListenUnix.

	server := grpc.NewServer()
	connectv1.RegisterConnectServiceServer(server, connectServer{})
	defer server.Stop()

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// Allow active RPCs to finish, but bound shutdown for stuck clients.
		timer := time.AfterFunc(5*time.Second, server.Stop)
		defer timer.Stop()
		server.GracefulStop()
	}()

	slog.Info("gRPC listening", "socket", path)
	err = server.Serve(listener)
	cancel()
	<-stopped
	if err != nil {
		return fmt.Errorf("serve gRPC: %w", err)
	}
	slog.Info("stopped", "socket", path)
	return nil
}
