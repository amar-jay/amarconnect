// Package quic implements the QUIC peer transport.
package quic

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"syscall"
	"time"

	"github.com/amar-jay/amarconnect/internal/transport"
	quicgo "github.com/quic-go/quic-go"
)

const (
	quicPeerProtocol = "amarconnect-quic/1"
	peerTimeout      = 5 * time.Second
)

type peerTransport struct {
	listen   string
	tls      *transport.PeerTLS
	identify func([]string) (string, error)
}

// New builds a QUIC peer transport with the broker's credentials.
func New(listen string, credentials *transport.PeerTLS, identify func([]string) (string, error)) transport.QUICTransport {
	return peerTransport{listen: listen, tls: credentials, identify: identify}
}

type quicStream struct {
	*quicgo.Stream
	conn *quicgo.Conn
}

func (s quicStream) LocalAddr() net.Addr  { return s.conn.LocalAddr() }
func (s quicStream) RemoteAddr() net.Addr { return s.conn.RemoteAddr() }

type quicPeerConn struct{ quicStream }

func (c quicPeerConn) Close() error { return c.conn.CloseWithError(0, "") }

type quicConnectError struct{ error }

func (e quicConnectError) Unwrap() error { return e.error }

func (peerTransport) CanFallback(err error) bool {
	var connectErr quicConnectError
	var dnsErr *net.DNSError
	if !errors.As(err, &connectErr) || errors.As(err, &dnsErr) {
		return false
	}
	var handshakeTimeout *quicgo.HandshakeTimeoutError
	return errors.As(err, &handshakeTimeout) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ETIMEDOUT)
}

func (p peerTransport) Dial(ctx context.Context, endpoint, identity string, timeout time.Duration) (net.Conn, error) {
	return transport.Dial(ctx, func() (net.Conn, error) {
		dialCtx := ctx
		cancel := func() {}
		if timeout > 0 {
			dialCtx, cancel = context.WithTimeout(ctx, timeout)
		}
		conn, err := quicgo.DialAddr(dialCtx, endpoint, p.tls.ClientConfig(identity, quicPeerProtocol), &quicgo.Config{
			MaxIncomingStreams:    -1,
			MaxIncomingUniStreams: -1,
		})
		cancel()
		if err != nil {
			return nil, quicConnectError{err}
		}
		stream, err := conn.OpenStreamSync(ctx)
		if err != nil {
			conn.CloseWithError(0, "")
			return nil, err
		}
		return quicPeerConn{quicStream{Stream: stream, conn: conn}}, nil
	})
}

func (p peerTransport) Serve(ctx context.Context, slots chan struct{}, handler transport.PeerHandler) error {
	if p.listen == "" {
		return nil
	}
	config := p.tls.ServerConfig(quicPeerProtocol)
	config.VerifyConnection = func(state tls.ConnectionState) error {
		_, err := p.identifyQUIC(state)
		return err
	}
	listener, err := quicgo.ListenAddr(p.listen, config, &quicgo.Config{
		HandshakeIdleTimeout:       peerTimeout,
		MaxIdleTimeout:             peerTimeout,
		MaxIncomingStreams:         1,
		RequireStreamCreditRelease: true,
		MaxIncomingUniStreams:      -1,
	})
	if err != nil {
		return err
	}
	defer listener.Close()
	slog.Info("QUIC peer listener ready", "address", listener.Addr())
	for {
		conn, err := listener.Accept(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
		default:
			conn.CloseWithError(1, "peer connection limit reached")
			continue
		}
		release, err := transport.AdmitInbound(ctx)
		if err != nil {
			<-slots
			conn.CloseWithError(1, "connection budget exhausted")
			continue
		}
		go func() {
			defer func() { <-slots }()
			defer release()
			defer conn.CloseWithError(0, "")
			p.serveQUICConnection(ctx, conn, handler)
		}()
	}
}

func (p peerTransport) identifyQUIC(state tls.ConnectionState) (string, error) {
	names, err := transport.VerifiedDNSNames(state, quicPeerProtocol)
	if err != nil {
		return "", err
	}
	return p.identify(names)
}

func (p peerTransport) serveQUICConnection(ctx context.Context, conn *quicgo.Conn, handler transport.PeerHandler) {
	peer, err := p.identifyQUIC(conn.ConnectionState().TLS)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, peerTimeout)
	defer cancel()
	stop := context.AfterFunc(conn.Context(), cancel)
	defer stop()
	closeOnCancel := context.AfterFunc(ctx, func() { conn.CloseWithError(0, "") })
	defer closeOnCancel()

	stream, err := conn.AcceptStream(ctx)
	if err != nil {
		return
	}
	transport.ServePeerStream(ctx, quicStream{Stream: stream, conn: conn}, peerTimeout, func(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
		return handler(ctx, peer, msg, send)
	})
	// Close the send side and let the client close the connection after it
	// reads the reply. Closing the connection here could discard queued bytes.
	stream.Close()
	<-ctx.Done()
}
