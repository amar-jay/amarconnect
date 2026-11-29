package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"

	"amarconnect/internal/messaging"
	"amarconnect/internal/transport"
)

func run(ctx context.Context, path string, routes map[string]string, limits messaging.Limits) error {
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return fmt.Errorf("listen on %s: %w", path, err)
	}
	defer listener.Close()

	slog.Info("listening", "socket", path)
	if err := transport.Serve(ctx, listener, messaging.New(routes, limits).Handle); err != nil {
		return fmt.Errorf("serve Unix socket: %w", err)
	}
	slog.Info("stopped", "socket", path)
	return nil
}
