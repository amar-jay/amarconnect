package peerrpc

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"time"

	"amarconnect/api/frame"
	"amarconnect/internal/transport"
)

const peerProtocol = "amarconnect/1"

// peerConn closes the underlying socket immediately so a discarded connection
// cannot block on a TLS close notification.
type peerConn struct{ *tls.Conn }

func (c peerConn) Close() error { return c.NetConn().Close() }

type tcpConnectError struct{ error }

func (e tcpConnectError) Unwrap() error { return e.error }

func (t *peerTLS) dialTCP(ctx context.Context, address, identity string, connectTimeout time.Duration) (net.Conn, error) {
	return t.dialTLS(ctx, identity, func() (net.Conn, error) {
		raw, err := (&net.Dialer{Timeout: connectTimeout}).DialContext(ctx, "tcp", address)
		if err != nil {
			return nil, tcpConnectError{err}
		}
		return raw, nil
	})
}

func (t *peerTLS) dialTLS(ctx context.Context, identity string, dial func() (net.Conn, error)) (net.Conn, error) {
	return transport.Dial(ctx, func() (net.Conn, error) {
		raw, err := dial()
		if err != nil {
			return nil, err
		}
		conn := tls.Client(raw, t.clientConfig(identity, peerProtocol))
		if err := conn.HandshakeContext(ctx); err != nil {
			raw.Close()
			return nil, err
		}
		return peerConn{conn}, nil
	})
}

// serveTCP accepts bounded authenticated TCP connections. The resolver maps a
// verified certificate's DNS names to the peer identity used by the handler.
func (t *peerTLS) serveTCP(ctx context.Context, address string, slots chan struct{}, handshakeTimeout time.Duration, resolve func([]string) (string, error), handle func(context.Context, string, net.Conn)) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return err
	}
	slog.Info("TCP peer listener ready", "address", listener.Addr())
	return t.serveTLS(ctx, listener, slots, handshakeTimeout, resolve, handle)
}

func (t *peerTLS) serveTLS(ctx context.Context, listener net.Listener, slots chan struct{}, handshakeTimeout time.Duration, resolve func([]string) (string, error), handle func(context.Context, string, net.Conn)) error {
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	for {
		raw, err := transport.Accept(ctx, listener)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				defer raw.Close()
				config := t.config.Clone()
				config.ClientAuth = tls.RequireAndVerifyClientCert
				var identity string
				config.VerifyConnection = func(state tls.ConnectionState) error {
					names, err := verifiedDNSNames(state, peerProtocol)
					if err != nil {
						return err
					}
					identity, err = resolve(names)
					return err
				}
				conn := tls.Server(raw, config)
				handshakeCtx, cancel := context.WithTimeout(ctx, handshakeTimeout)
				err := conn.HandshakeContext(handshakeCtx)
				cancel()
				if err != nil {
					slog.Warn("peer handshake rejected", "code", frame.ErrorCodePermissionDenied)
					return
				}
				handle(ctx, identity, peerConn{conn})
			}()
		default:
			raw.Close()
		}
	}
}
