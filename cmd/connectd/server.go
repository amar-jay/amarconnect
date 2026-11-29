package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"
)

func run(ctx context.Context, path string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return fmt.Errorf("listen on %s: %w", path, err)
	}
	defer listener.Close() // Also removes the socket created by ListenUnix.

	go func() {
		<-ctx.Done()
		listener.Close()
	}()

	slog.Info("listening", "socket", path)
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil && errors.Is(err, net.ErrClosed) {
				slog.Info("stopped", "socket", path)
				return nil
			}
			return fmt.Errorf("accept connection: %w", err)
		}

		go func() {
			defer conn.Close()
			conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := fmt.Fprintln(conn, "Hello, world!"); err != nil {
				slog.Warn("send greeting failed", "error", err)
			}
		}()
	}
}
