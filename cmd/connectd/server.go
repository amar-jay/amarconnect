package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"

	"amarconnect/api/frame"
	"amarconnect/internal/messaging"
	"amarconnect/internal/peers"
	"amarconnect/internal/transport"
)

func run(ctx context.Context, cfg config, configDir string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	path := cfg.Socket
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return fmt.Errorf("listen on %s: %w", path, err)
	}
	defer listener.Close()

	broker := messaging.New(cfg.Services, cfg.limits())
	handle := broker.Handle
	if cfg.Network != nil {
		gateway, err := peers.New(*cfg.Network, configDir)
		if err != nil {
			return fmt.Errorf("configure peers: %w", err)
		}
		if cfg.Network.Listen != "" {
			go func() {
				if err := gateway.Serve(ctx, broker.Handle); err != nil && ctx.Err() == nil {
					slog.Error("peer listener failed", "error", err)
				}
			}()
		}
		handle = func(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
			if msg.Peer == "" {
				return broker.Handle(ctx, msg, send)
			}
			reply, err := gateway.Forward(ctx, msg)
			if err != nil {
				return err
			}
			return send(reply)
		}
	} else {
		handle = func(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
			if msg.Peer != "" {
				return &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "peer networking is disabled"}
			}
			return broker.Handle(ctx, msg, send)
		}
	}

	slog.Info("listening", "socket", path)
	if err := transport.Serve(ctx, listener, handle); err != nil {
		return fmt.Errorf("serve Unix socket: %w", err)
	}
	slog.Info("stopped", "socket", path)
	return nil
}
