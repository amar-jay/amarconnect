package peers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"amarconnect/api/frame"
	"amarconnect/internal/transport"
	"amarconnect/internal/transport/tcptls"
)

func validIdentity(name string) bool {
	if len(name) > 253 || net.ParseIP(name) != nil {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '-' {
				return false
			}
		}
	}
	return true
}

const (
	peerTimeout     = 5 * time.Second
	connectionLimit = 32
	serverIdle      = 30 * time.Second
)

// QUICFactory wires the full broker's QUIC implementation to shared credentials.
type QUICFactory func(string, *transport.PeerTLS, func([]string) (string, error)) transport.QUICTransport

// TailcatFactory connects the embedded tunnel to the broker's credentials.
type TailcatFactory func(transport.TailcatConfig, string, *transport.PeerTLS, func([]string) (string, error)) (transport.TailcatTransport, error)

// PeerRPC carries unary reads over TCP/TLS and configured fallbacks.
type PeerRPC struct {
	tcp       transport.PeerTransport
	tailcat   transport.TailcatTransport
	quic      transport.QUICTransport
	endpoints map[string]Peer
	pool      *connectionPool
}

func NewPeerRPC(cfg Config, dir string, newTailcat TailcatFactory, newQUIC QUICFactory) (*PeerRPC, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if cfg.Certificate == "" || cfg.PrivateKey == "" || cfg.CA == "" {
		return nil, fmt.Errorf("network requires certificate, private_key, and ca paths")
	}

	quicListen := cfg.QUICListen
	if quicListen != "" && newQUIC == nil {
		return nil, fmt.Errorf("QUIC requires connectd-full")
	}
	if quicListen != "" && !validHostPort(quicListen, true) {
		return nil, fmt.Errorf("quic_listen requires a UDP host:port address")
	}
	identities := make(map[string]bool)
	for name, peer := range cfg.Peers {
		if name == "" || !validIdentity(peer.Identity) || identities[peer.Identity] {
			return nil, fmt.Errorf("peer %q requires a unique lowercase DNS identity", name)
		}
		identities[peer.Identity] = true
		if peer.MaxConnections < 0 || peer.MaxConnections > connectionLimit {
			return nil, fmt.Errorf("peer %q: max_connections must be between 0 and %d", name, connectionLimit)
		}
		if peer.QUICAddress != "" && (peer.Address == "" || !validHostPort(peer.QUICAddress, false)) {
			return nil, fmt.Errorf("peer %q: quic_address requires a UDP host:port and a TCP address", name)
		}
		if peer.TailcatAddress != "" {
			return nil, fmt.Errorf("peer %q: replace tailcat_address with tailcat_addr_file and tailcat_port", name)
		}
		if (peer.TailcatAddrFile != "" || peer.TailcatPort != 0) && peer.QUICAddress == "" {
			return nil, fmt.Errorf("peer %q: Tailcat requires quic_address", name)
		}
		if peer.QUICAddress != "" && newQUIC == nil {
			return nil, fmt.Errorf("peer %q: QUIC requires connectd-full", name)
		}
		if peer.Address != "" {
			host, port, err := net.SplitHostPort(peer.Address)
			if err != nil || host == "" || port == "" {
				return nil, fmt.Errorf("peer %q requires a host:port address", name)
			}
		}
	}
	usesTailcat := cfg.UsesTailcat()
	if usesTailcat && newTailcat == nil {
		return nil, fmt.Errorf("Tailcat requires connectd-full")
	}
	if usesTailcat && cfg.Tailcat == nil {
		return nil, fmt.Errorf("Tailcat peers require a [network.tailcat] table")
	}
	path := func(name string) string {
		if filepath.IsAbs(name) || name == "" {
			return name
		}
		return filepath.Join(dir, name)
	}
	tls, err := transport.LoadPeerTLS(path(cfg.Certificate), path(cfg.PrivateKey), path(cfg.CA))
	if err != nil {
		return nil, err
	}
	rpc := &PeerRPC{endpoints: cfg.Peers, pool: newConnectionPool(cfg.Peers)}
	rpc.tcp = tcptls.New(cfg.Listen, tls, rpc.identify, peerTimeout, serverIdle)
	if newQUIC != nil {
		rpc.quic = newQUIC(quicListen, tls, rpc.identify)
	}
	if cfg.Tailcat != nil {
		settings := transport.TailcatConfig{
			ServerKeyFile: cfg.Tailcat.ServerKeyFile, ClientKeyFile: cfg.Tailcat.ClientKeyFile,
			ListenPort: cfg.Tailcat.ListenPort, Routes: make(map[string]transport.TailcatRoute),
		}
		for name, peer := range cfg.Peers {
			if peer.TailcatAddrFile != "" || peer.TailcatPort != 0 || peer.TailcatNodeKey != "" {
				settings.Routes[name] = transport.TailcatRoute{AddrFile: peer.TailcatAddrFile, Port: peer.TailcatPort, NodeKey: peer.TailcatNodeKey}
			}
		}
		rpc.tailcat, err = newTailcat(settings, dir, tls, rpc.identify)
		if err != nil {
			return nil, err
		}
	}
	return rpc, nil
}

func validHostPort(address string, listen bool) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || (!listen && host == "") {
		return false
	}
	value, err := strconv.ParseUint(port, 10, 16)
	return err == nil && (listen || value > 0)
}

func (p *PeerRPC) Close() {
	p.pool.close()
	if p.tailcat != nil {
		p.tailcat.Close()
	}
}

func (p *PeerRPC) identify(names []string) (string, error) {
	var matched string
	for name, peer := range p.endpoints {
		if !slices.Contains(names, peer.Identity) {
			continue
		}
		if matched != "" {
			return "", fmt.Errorf("ambiguous peer identity")
		}
		matched = name
	}
	if matched == "" {
		return "", fmt.Errorf("unknown peer identity")
	}
	return matched, nil
}

func (p *PeerRPC) Serve(ctx context.Context, handler transport.PeerHandler) error {
	slots := make(chan struct{}, connectionLimit)
	var listeners sync.WaitGroup
	for _, entry := range []struct {
		name string
		link transport.PeerTransport
	}{
		{"tcp", p.tcp},
		{"quic", p.quic},
		{"tailcat", p.tailcat},
	} {
		if entry.link == nil {
			continue
		}
		listeners.Go(func() {
			if err := entry.link.Serve(ctx, slots, handler); err != nil && ctx.Err() == nil {
				slog.Error("peer listener failed", "transport", entry.name, "error", err)
			}
		})
	}
	listeners.Wait()
	return nil
}

func (p *PeerRPC) Exchange(ctx context.Context, name string, msg transport.Message) (transport.Message, error) {
	peer, ok := p.endpoints[name]
	if !ok {
		return transport.Message{}, &transport.ReplyError{Code: frame.ErrorCodeNotFound, Message: "unknown peer"}
	}
	if peer.Address == "" {
		return transport.Message{}, &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "peer has no outbound address"}
	}
	ctx, cancel := context.WithTimeout(ctx, peerTimeout)
	defer cancel()
	viaTailcat := false
	conn, pool, err := p.pool.acquire(ctx, name, func(ctx context.Context) (net.Conn, error) {
		var timeout time.Duration
		if peer.QUICAddress != "" {
			timeout = 2 * time.Second
		}
		conn, err := p.tcp.Dial(ctx, peer.Address, peer.Identity, timeout)
		if peer.QUICAddress != "" && ctx.Err() == nil && tcptls.CanFallback(err) {
			slog.Debug("trying QUIC peer fallback", "peer", name)
			var quicTimeout time.Duration
			if peer.TailcatAddrFile != "" {
				quicTimeout = time.Second
			}
			conn, err = p.quic.Dial(ctx, peer.QUICAddress, peer.Identity, quicTimeout)
			if peer.TailcatAddrFile != "" && ctx.Err() == nil && p.quic.CanFallback(err) {
				slog.Debug("trying embedded Tailcat fallback", "peer", name)
				viaTailcat = true
				conn, err = p.tailcat.Dial(ctx, name, peer.Identity, 0)
			}
		}
		if err != nil {
			if transport.ErrorCode(err) == frame.ErrorCodeResourceExhausted {
				return nil, err
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "peer connection failed"}
		}
		return conn, nil
	})
	if err != nil {
		return transport.Message{}, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	reply, advertisedReuse, err := transport.ExchangePeer(ctx, conn, msg)
	var remoteError *transport.ReplyError
	reusable := !viaTailcat && advertisedReuse && (err == nil || errors.As(err, &remoteError)) && ctx.Err() == nil
	stopped := stop()
	p.pool.release(pool, conn, reusable && stopped)
	if !errors.As(err, &remoteError) && transport.ErrorCode(err) == frame.ErrorCodeInternal {
		return transport.Message{}, &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "peer exchange failed"}
	}
	return reply, err
}
