// Package peers routes authorized reads between brokers.
package peers

import (
	"context"
	"log/slog"

	"github.com/amar-jay/amarconnect/api/frame"
	"github.com/amar-jay/amarconnect/internal/transport"
)

type Gateway struct {
	peers     map[string]Peer
	transport Transport
}

func New(config Config, network Transport) (*Gateway, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}
	return &Gateway{peers: config.Peers, transport: network}, nil
}

func (g *Gateway) Close() { g.transport.Close() }

func (g *Gateway) Serve(ctx context.Context, local func(context.Context, transport.Message, func(transport.Message) error) error) error {
	return g.transport.Serve(ctx, func(ctx context.Context, name string, msg transport.Message, send func(transport.Message) error) error {
		peer, known := g.peers[name]
		if !known || !peer.allows(msg) {
			slog.Warn("peer request denied", "peer", name, "code", frame.ErrorCodePermissionDenied)
			return failure(frame.ErrorCodePermissionDenied, "peer request not authorized")
		}
		if err := local(ctx, msg, send); err != nil {
			slog.Warn("peer read failed", "peer", name, "code", transport.ErrorCode(err))
			return publicReadError(err)
		}
		return nil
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
	if _, ok := g.peers[name]; !ok {
		return reply, failure(frame.ErrorCodeNotFound, "unknown peer")
	}
	msg.Peer = ""
	return g.transport.Exchange(ctx, name, msg)
}
