package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"

	"github.com/amar-jay/amarconnect/api/frame"
	"github.com/amar-jay/amarconnect/internal/messaging"
	"github.com/amar-jay/amarconnect/internal/peers"
	"github.com/amar-jay/amarconnect/internal/transport"
)

var _ peers.Transport = (*peers.PeerRPC)(nil)

func run(ctx context.Context, cfg config, configDir string, tailcatFactory peers.TailcatFactory, quicFactory peers.QUICFactory) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ctx = transport.WithConnectionBudget(ctx, 256, 192)
	ctx = transport.WithFrameBudget(ctx, 64<<20)

	gateway, err := configurePeers(cfg, configDir, tailcatFactory, quicFactory)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrPermission):
		slog.Warn("peer credentials unavailable; serving local requests", "error", err)
	case err != nil:
		return err
	case gateway != nil:
		defer func() {
			cancel()
			gateway.Close()
		}()
	}

	listener, err := listenUnix(cfg.Socket)
	if err != nil {
		return err
	}
	defer listener.Close()
	broker := messaging.New(cfg.Services, cfg.limits())
	if cfg.LocalSocket != "" {
		local, err := listenUnix(cfg.LocalSocket)
		if err != nil {
			return err
		}
		defer local.Close()
		slog.Info("local-only listener ready", "socket", cfg.LocalSocket)
		go func() {
			if err := transport.Serve(ctx, local, func(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
				if msg.Peer != "" {
					return &transport.ReplyError{Code: frame.ErrorCodePermissionDenied, Message: "local-only endpoint forbids peer routing"}
				}
				return broker.Handle(ctx, msg, send)
			}); err != nil && ctx.Err() == nil {
				slog.Error("local-only listener failed", "error", err)
				cancel()
			}
		}()
	}
	if gateway != nil && (cfg.Network.Listen != "" || cfg.Network.QUICListen != "" || (cfg.Network.Tailcat != nil && cfg.Network.Tailcat.ListenPort != 0)) {
		go func() {
			if err := gateway.Serve(ctx, broker.Handle); err != nil && ctx.Err() == nil {
				slog.Error("peer listener failed", "error", err)
			}
		}()
	}

	slog.Info("listening", "socket", cfg.Socket)
	if err := transport.Serve(ctx, listener, func(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
		originalTopic := msg.Topic
		msg = cfg.resolveAlias(msg)
		if msg.Peer == "" {
			return broker.Handle(ctx, msg, send)
		}
		if gateway == nil {
			message := "peer networking is disabled"
			if cfg.Network != nil {
				message = "peer networking is unavailable"
			}
			return &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: message}
		}
		reply, err := gateway.Forward(ctx, msg)
		if err != nil {
			return err
		}
		if msg.Kind == frame.KindLatest {
			reply.Topic = originalTopic
		}
		return send(reply)
	}); err != nil {
		return fmt.Errorf("serve Unix socket: %w", err)
	}
	slog.Info("stopped", "socket", cfg.Socket)
	return nil
}

func configurePeers(cfg config, dir string, tailcat peers.TailcatFactory, quic peers.QUICFactory) (*peers.Gateway, error) {
	if cfg.Network == nil {
		return nil, nil
	}
	network, err := peers.NewPeerRPC(*cfg.Network, dir, tailcat, quic)
	if err != nil {
		return nil, fmt.Errorf("configure peer transport: %w", err)
	}
	gateway, err := peers.New(*cfg.Network, network)
	if err != nil {
		network.Close()
		return nil, fmt.Errorf("configure peers: %w", err)
	}
	return gateway, nil
}

func listenUnix(path string) (*net.UnixListener, error) {
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", path, err)
	}
	return listener, nil
}

// resolveAlias applies exactly one alias on requests arriving on the routed socket.
func (cfg config) resolveAlias(msg transport.Message) transport.Message {
	if msg.Peer != "" {
		return msg
	}
	var name *string
	var aliases map[string]peerAlias
	switch msg.Kind {
	case frame.KindCall:
		name, aliases = &msg.Service, cfg.ServiceAliases
	case frame.KindLatest, frame.KindSubscribe, frame.KindPublish:
		name, aliases = &msg.Topic, cfg.TopicAliases
	default:
		return msg
	}
	if alias, ok := aliases[*name]; ok {
		msg.Peer = alias.Peer
		if alias.Name != "" {
			*name = alias.Name
		}
	}
	return msg
}
