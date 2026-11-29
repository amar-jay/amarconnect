// Package peers routes authorized reads between brokers.
package peers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"time"

	"amarconnect/api/frame"
	"amarconnect/internal/transport"
)

const (
	timeout         = 5 * time.Second
	connectionLimit = 32
	serverIdle      = 30 * time.Second
)

type Gateway struct {
	config Config
	tls    *transport.PeerTLS
	pool   *connectionPool
}

func New(config Config, dir string) (*Gateway, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}
	path := func(name string) string {
		if filepath.IsAbs(name) || name == "" {
			return name
		}
		return filepath.Join(dir, name)
	}
	tls, err := transport.LoadPeerTLS(path(config.Certificate), path(config.PrivateKey), path(config.CA))
	if err != nil {
		return nil, err
	}
	return &Gateway{config: config, tls: tls, pool: newConnectionPool(config.Peers)}, nil
}

// Close releases idle outbound connections.
func (g *Gateway) Close() { g.pool.close() }

func (g *Gateway) identify(names []string) (string, error) {
	var matched string
	for name, peer := range g.config.Peers {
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

func (g *Gateway) Serve(ctx context.Context, local func(context.Context, transport.Message, func(transport.Message) error) error) error {
	return g.tls.Serve(ctx, g.config.Listen, connectionLimit, timeout, g.identify, func(ctx context.Context, name string, conn net.Conn) {
		peer := g.config.Peers[name]
		transport.ServePeerConn(ctx, conn, serverIdle, func(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
			if !peer.allows(msg) {
				slog.Warn("peer request denied", "peer", name, "code", frame.ErrorCodePermissionDenied)
				return failure(frame.ErrorCodePermissionDenied, "peer request not authorized")
			}
			if err := local(ctx, msg, send); err != nil {
				slog.Warn("peer read failed", "peer", name, "code", transport.ErrorCode(err))
				return publicReadError(err)
			}
			return nil
		})
	})
}

func (g *Gateway) Forward(ctx context.Context, msg transport.Message) (reply transport.Message, err error) {
	name := msg.Peer
	defer func() {
		if err != nil && transport.ErrorCode(err) != frame.ErrorCodeCanceled {
			slog.Warn("peer request failed", "peer", name, "code", transport.ErrorCode(err))
		}
	}()
	if err := validateRead(msg); err != nil {
		return reply, err
	}
	peer, ok := g.config.Peers[name]
	if !ok {
		return reply, failure(frame.ErrorCodeNotFound, "unknown peer")
	}
	if peer.Address == "" {
		return reply, failure(frame.ErrorCodeUnavailable, "peer has no outbound address")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, pool, err := g.pool.acquire(ctx, name, func(ctx context.Context) (net.Conn, error) {
		conn, err := g.tls.Dial(ctx, peer.Address, peer.Identity)
		if err != nil && ctx.Err() == nil {
			return nil, failure(frame.ErrorCodeUnavailable, "peer TLS connection failed")
		}
		if ctx.Err() != nil && err != nil {
			return nil, ctx.Err()
		}
		return conn, err
	})
	if err != nil {
		return reply, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	msg.Peer = ""
	var advertisedReuse bool
	reply, advertisedReuse, err = transport.ExchangePeer(ctx, conn, msg)
	var remoteError *transport.ReplyError
	reusable := advertisedReuse && (err == nil || errors.As(err, &remoteError)) && ctx.Err() == nil
	stopped := stop()
	g.pool.release(pool, conn, reusable && stopped)

	if !errors.As(err, &remoteError) && transport.ErrorCode(err) == frame.ErrorCodeInternal {
		return transport.Message{}, failure(frame.ErrorCodeUnavailable, "peer exchange failed")
	}
	return reply, err
}
