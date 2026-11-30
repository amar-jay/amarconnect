package app

import (
	"context"
	"fmt"
	"log/slog"
	"net"

	"amarconnect/api/frame"
	"amarconnect/internal/messaging"
	"amarconnect/internal/peers"
	"amarconnect/internal/transport"
	"amarconnect/internal/transport/peerrpc"
)

var _ peers.Transport = (*peerrpc.PeerRPC)(nil)

func run(ctx context.Context, cfg config, configDir string, tailcatFactory TailcatFactory) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ctx = transport.WithConnectionBudget(ctx, 256, 192)
	ctx = transport.WithFrameBudget(ctx, 64<<20)

	var gateway *peers.Gateway
	if cfg.Network != nil {
		config := cfg.Network
		endpoints := make(map[string]peerrpc.PeerEndpoint, len(config.Peers))
		for name, peer := range config.Peers {
			if peer.TailcatAddress != "" {
				return fmt.Errorf("peer %q: replace tailcat_address with tailcat_addr_file and tailcat_port", name)
			}
			endpoints[name] = peerrpc.PeerEndpoint{Address: peer.Address, QUICAddress: peer.QUICAddress, UseTailcat: peer.TailcatAddrFile != "", Identity: peer.Identity, MaxConnections: peer.MaxConnections}
		}
		var tailcat peerrpc.Tailcat
		if config.UsesTailcat() {
			if tailcatFactory == nil {
				return fmt.Errorf("Tailcat requires connectd-full")
			}
			var err error
			tailcat, err = tailcatFactory(*config, configDir)
			if err != nil {
				return err
			}
		}
		network, err := peerrpc.NewPeerRPC(config.Listen, config.QUICListen, config.Certificate, config.PrivateKey, config.CA, configDir, endpoints, tailcat)
		if err != nil {
			if tailcat != nil {
				tailcat.Close()
			}
			return fmt.Errorf("configure peer transport: %w", err)
		}
		gateway, err = peers.New(*config, network)
		if err != nil {
			network.Close()
			return fmt.Errorf("configure peers: %w", err)
		}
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
			return &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "peer networking is disabled"}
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
