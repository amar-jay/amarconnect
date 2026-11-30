// Package tcptls implements the direct TCP/TLS peer transport.
package tcptls

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"syscall"
	"time"

	"github.com/amar-jay/amarconnect/internal/transport"
)

type tcpConnectError struct{ error }

func (e tcpConnectError) Unwrap() error { return e.error }

type tcpTransport struct {
	tls                    *transport.PeerTLS
	listen                 string
	identify               func([]string) (string, error)
	handshakeTimeout, idle time.Duration
}

func New(listen string, credentials *transport.PeerTLS, identify func([]string) (string, error), handshakeTimeout, idle time.Duration) transport.PeerTransport {
	return tcpTransport{tls: credentials, listen: listen, identify: identify, handshakeTimeout: handshakeTimeout, idle: idle}
}

func (t tcpTransport) Dial(ctx context.Context, endpoint, identity string, timeout time.Duration) (net.Conn, error) {
	return t.tls.DialTLS(ctx, identity, func() (net.Conn, error) {
		raw, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", endpoint)
		if err != nil {
			return nil, tcpConnectError{err}
		}
		return raw, nil
	})
}

func (t tcpTransport) Serve(ctx context.Context, slots chan struct{}, handler transport.PeerHandler) error {
	if t.listen == "" {
		return nil
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", t.listen)
	if err != nil {
		return err
	}
	slog.Info("TCP peer listener ready", "address", listener.Addr())
	return t.tls.ServeTLS(ctx, listener, slots, t.handshakeTimeout, t.identify, transport.ServeTLSRequests(t.idle, handler))
}

// CanFallback reports whether TCP failed before the TLS handshake.
func CanFallback(err error) bool {
	var connectErr tcpConnectError
	var dnsErr *net.DNSError
	if !errors.As(err, &connectErr) || errors.As(err, &dnsErr) {
		return false
	}
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ETIMEDOUT) ||
		errors.Is(err, context.DeadlineExceeded)
}
