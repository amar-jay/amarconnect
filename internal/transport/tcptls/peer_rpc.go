package tcptls

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"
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
	Address, Identity string
	MaxConnections    int
}

// PeerRPC carries unary peer requests over pooled TCP/TLS connections.
type PeerRPC struct {
	listen    string
	endpoints map[string]PeerEndpoint
	tls       *PeerTLS
	pool      *connectionPool
}

func NewPeerRPC(listen, certificate, privateKey, ca, dir string, endpoints map[string]PeerEndpoint) (*PeerRPC, error) {
	identities := make(map[string]bool)
	for name, peer := range endpoints {
		if name == "" || !validIdentity(peer.Identity) || identities[peer.Identity] {
			return nil, fmt.Errorf("peer %q requires a unique lowercase DNS identity", name)
		}
		identities[peer.Identity] = true
		if peer.MaxConnections < 0 || peer.MaxConnections > connectionLimit {
			return nil, fmt.Errorf("peer %q: max_connections must be between 0 and %d", name, connectionLimit)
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
	tls, err := LoadPeerTLS(path(certificate), path(privateKey), path(ca))
	if err != nil {
		return nil, err
	}
	return &PeerRPC{listen: listen, endpoints: endpoints, tls: tls, pool: newConnectionPool(endpoints)}, nil
}

func (p *PeerRPC) Close() { p.pool.close() }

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
	return p.tls.Serve(ctx, p.listen, connectionLimit, peerTimeout, p.identify, func(ctx context.Context, peer string, conn net.Conn) {
		transport.ServePeerConn(ctx, conn, serverIdle, func(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
			return handler(ctx, peer, msg, send)
		})
	})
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
	conn, pool, err := p.pool.acquire(ctx, name, func(ctx context.Context) (net.Conn, error) {
		conn, err := p.tls.Dial(ctx, peer.Address, peer.Identity)
		if err != nil {
			if transport.ErrorCode(err) == frame.ErrorCodeResourceExhausted {
				return nil, err
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "peer TLS connection failed"}
		}
		return conn, nil
	})
	if err != nil {
		return transport.Message{}, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	reply, advertisedReuse, err := transport.ExchangePeer(ctx, conn, msg)
	var remoteError *transport.ReplyError
	reusable := advertisedReuse && (err == nil || errors.As(err, &remoteError)) && ctx.Err() == nil
	stopped := stop()
	p.pool.release(pool, conn, reusable && stopped)
	if !errors.As(err, &remoteError) && transport.ErrorCode(err) == frame.ErrorCodeInternal {
		return transport.Message{}, &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "peer exchange failed"}
	}
	return reply, err
}
