package transport

import (
	"context"
	"net"
	"time"
)

// PeerTransport carries the same authenticated RPC over each peer path.
type PeerTransport interface {
	Dial(ctx context.Context, endpoint, identity string, connectTimeout time.Duration) (net.Conn, error)
	Serve(context.Context, chan struct{}, PeerHandler) error
}

// QUICTransport can distinguish initial connectivity errors from other failures.
type QUICTransport interface {
	PeerTransport
	CanFallback(error) bool
}

// TailcatTransport owns the persistent tunnel clients and listener.
type TailcatTransport interface {
	PeerTransport
	Close()
}

// TailcatConfig holds the local identity files and tunnel routes.
type TailcatConfig struct {
	ServerKeyFile, ClientKeyFile string
	DERPMapURL                   string
	DERPMapRefreshSeconds        uint32
	DERPRegionID                 int64
	ListenPort                   uint16
	Routes                       map[string]TailcatRoute
}

type TailcatRoute struct {
	AddrFile, NodeKey string
	Port              uint16
}
