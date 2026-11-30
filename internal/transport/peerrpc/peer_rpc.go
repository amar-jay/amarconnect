package peerrpc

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
	"syscall"
	"time"

	"amarconnect/api/frame"
	"amarconnect/internal/transport"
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

// PeerEndpoint describes an mTLS peer's address and certificate identity.
type PeerEndpoint struct {
	Address, QUICAddress, Identity string
	UseTailcat                     bool
	MaxConnections                 int
}

// Tailcat provides the full build's embedded peer tunnel.
type Tailcat interface {
	Listen(context.Context) (net.Listener, error)
	Dial(context.Context, string) (net.Conn, error)
	Close()
}

// PeerRPC carries unary reads over TCP/TLS and configured fallbacks.
type PeerRPC struct {
	tailcat            Tailcat
	listen, quicListen string
	endpoints          map[string]PeerEndpoint
	tls                *peerTLS
	pool               *connectionPool
}

func NewPeerRPC(listen, quicListen, certificate, privateKey, ca, dir string, endpoints map[string]PeerEndpoint, tailcat Tailcat) (*PeerRPC, error) {
	if quicListen != "" && !QUICAvailable {
		return nil, fmt.Errorf("QUIC requires connectd-full")
	}
	if quicListen != "" && !validHostPort(quicListen, true) {
		return nil, fmt.Errorf("quic_listen requires a UDP host:port address")
	}
	identities := make(map[string]bool)
	for name, peer := range endpoints {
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
		if peer.UseTailcat && (tailcat == nil || peer.QUICAddress == "") {
			return nil, fmt.Errorf("peer %q: Tailcat requires QUIC and Tailcat configuration", name)
		}
		if peer.QUICAddress != "" && !QUICAvailable {
			return nil, fmt.Errorf("peer %q: QUIC requires connectd-full", name)
		}
		if peer.Address != "" {
			host, port, err := net.SplitHostPort(peer.Address)
			if err != nil || host == "" || port == "" {
				return nil, fmt.Errorf("peer %q requires a host:port address", name)
			}
		}
	}
	path := func(name string) string {
		if filepath.IsAbs(name) || name == "" {
			return name
		}
		return filepath.Join(dir, name)
	}
	tls, err := loadPeerTLS(path(certificate), path(privateKey), path(ca))
	if err != nil {
		return nil, err
	}
	return &PeerRPC{tailcat: tailcat, listen: listen, quicListen: quicListen, endpoints: endpoints, tls: tls, pool: newConnectionPool(endpoints)}, nil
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
	handleTLS := func(ctx context.Context, peer string, conn net.Conn) {
		transport.ServePeerConn(ctx, conn, serverIdle, func(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
			return handler(ctx, peer, msg, send)
		})
	}
	var listeners sync.WaitGroup
	start := func(name string, serve func() error) {
		listeners.Go(func() {
			if err := serve(); err != nil && ctx.Err() == nil {
				slog.Error("peer listener failed", "transport", name, "error", err)
			}
		})
	}
	if p.listen != "" {
		start("tcp", func() error {
			return p.tls.serveTCP(ctx, p.listen, slots, peerTimeout, p.identify, handleTLS)
		})
	}
	if p.quicListen != "" {
		start("quic", func() error { return p.serveQUIC(ctx, slots, handler) })
	}
	if p.tailcat != nil {
		start("tailcat", func() error {
			listener, err := p.tailcat.Listen(ctx)
			if err != nil || listener == nil {
				return err
			}
			slog.Info("Tailcat peer listener ready")
			return p.tls.serveTLS(ctx, listener, slots, peerTimeout, p.identify, handleTLS)
		})
	}
	listeners.Wait()
	return nil
}

func canFallback(err error) bool {
	var connectErr tcpConnectError
	var dnsErr *net.DNSError
	if !errors.As(err, &connectErr) || errors.As(err, &dnsErr) {
		return false
	}
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ETIMEDOUT) ||
		errors.Is(err, context.DeadlineExceeded)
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
		conn, err := p.tls.dialTCP(ctx, peer.Address, peer.Identity, timeout)
		if peer.QUICAddress != "" && ctx.Err() == nil && canFallback(err) {
			slog.Debug("trying QUIC peer fallback", "peer", name)
			var quicTimeout time.Duration
			if peer.UseTailcat {
				quicTimeout = time.Second
			}
			conn, err = p.tls.dialQUIC(ctx, peer.QUICAddress, peer.Identity, quicTimeout)
			if peer.UseTailcat && ctx.Err() == nil && canFallbackQUIC(err) {
				slog.Debug("trying embedded Tailcat fallback", "peer", name)
				viaTailcat = true
				conn, err = p.tls.dialTLS(ctx, peer.Identity, func() (net.Conn, error) {
					return p.tailcat.Dial(ctx, name)
				})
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
