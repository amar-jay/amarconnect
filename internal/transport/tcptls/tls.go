package tcptls

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"amarconnect/api/frame"
	"amarconnect/internal/transport"
)

const peerProtocol = "amarconnect/1"

// PeerTLS provides authenticated TCP connections for broker traffic.
type PeerTLS struct {
	config *tls.Config
}

func LoadPeerTLS(certificate, privateKey, ca string) (*PeerTLS, error) {
	cert, err := tls.LoadX509KeyPair(certificate, privateKey)
	if err != nil {
		return nil, fmt.Errorf("load network certificate: %w", err)
	}
	pem, err := os.ReadFile(ca)
	if err != nil {
		return nil, fmt.Errorf("load network CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("network CA contains no certificates")
	}
	return &PeerTLS{config: &tls.Config{
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{peerProtocol},
		Certificates: []tls.Certificate{cert},
		RootCAs:      roots,
		ClientCAs:    roots,
	}}, nil
}

// peerConn closes the underlying socket immediately so a discarded connection
// cannot block on a TLS close notification.
type peerConn struct{ *tls.Conn }

func (c peerConn) Close() error { return c.NetConn().Close() }

func (t *PeerTLS) Dial(ctx context.Context, address, identity string) (net.Conn, error) {
	config := t.config.Clone()
	config.ServerName = identity
	config.VerifyConnection = func(state tls.ConnectionState) error {
		names, err := verifiedDNSNames(state)
		if err != nil {
			return err
		}
		if !slices.Contains(names, identity) {
			return fmt.Errorf("unexpected peer identity")
		}
		return nil
	}
	return transport.Dial(ctx, func() (net.Conn, error) {
		conn, err := (&tls.Dialer{Config: config}).DialContext(ctx, "tcp", address)
		if err != nil {
			return nil, err
		}
		return peerConn{conn.(*tls.Conn)}, nil
	})
}

func verifiedDNSNames(state tls.ConnectionState) ([]string, error) {
	if state.NegotiatedProtocol != peerProtocol || len(state.PeerCertificates) == 0 {
		return nil, fmt.Errorf("missing peer certificate or protocol")
	}
	names := slices.Clone(state.PeerCertificates[0].DNSNames)
	for i := range names {
		names[i] = strings.ToLower(names[i])
	}
	return names, nil
}

// Serve accepts bounded authenticated TCP connections. The resolver maps a
// verified certificate's DNS names to the peer identity used by the handler.
func (t *PeerTLS) Serve(ctx context.Context, address string, limit int, handshakeTimeout time.Duration, resolve func([]string) (string, error), handle func(context.Context, string, net.Conn)) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	slots := make(chan struct{}, limit)
	slog.Info("peer listener ready", "address", listener.Addr())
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
					names, err := verifiedDNSNames(state)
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
