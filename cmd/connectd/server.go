package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"time"

	connectv1 "amarconnect/api/connect/v1"
	"amarconnect/internal/messaging"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type connectServer struct {
	*messaging.Broker
}

func (*connectServer) Hello(_ context.Context, req *connectv1.HelloRequest) (*connectv1.HelloResponse, error) {
	name := req.GetName()
	if name == "" {
		name = "world"
	}
	return &connectv1.HelloResponse{Message: "Hello, " + name + "!"}, nil
}

func run(ctx context.Context, path string, routes map[string]string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return fmt.Errorf("listen on %s: %w", path, err)
	}
	defer listener.Close() // Also removes the socket created by ListenUnix.

	server := grpc.NewServer()
	services := make(map[string]connectv1.LocalServiceClient, len(routes))
	for name, path := range routes {
		conn, err := grpc.NewClient("unix://"+path, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithDisableRetry())
		if err != nil {
			return fmt.Errorf("configure service %s: %w", name, err)
		}
		defer conn.Close()
		services[name] = connectv1.NewLocalServiceClient(conn)
	}
	connectv1.RegisterConnectServiceServer(server, &connectServer{Broker: messaging.New(services)})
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
