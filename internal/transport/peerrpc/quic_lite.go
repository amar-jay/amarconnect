//go:build !connectd_full

package peerrpc

import (
	"context"
	"errors"
	"net"
	"time"

	"amarconnect/internal/transport"
)

const QUICAvailable = false

var errQUICUnavailable = errors.New("QUIC requires connectd-full")

func (*peerTLS) dialQUIC(context.Context, string, string, time.Duration) (net.Conn, error) {
	return nil, errQUICUnavailable
}

func (*PeerRPC) serveQUIC(context.Context, chan struct{}, transport.PeerHandler) error {
	return errQUICUnavailable
}

func canFallbackQUIC(error) bool { return false }
