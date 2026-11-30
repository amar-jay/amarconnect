package transport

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

	"github.com/amar-jay/amarconnect/api/frame"
)

const StreamPeerProtocol = "amarconnect/1"

// PeerTLS holds the shared peer credentials and trust roots.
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
		NextProtos:   []string{StreamPeerProtocol},
		Certificates: []tls.Certificate{cert},
		RootCAs:      roots,
		ClientCAs:    roots,
	}}, nil
}

func (t *PeerTLS) ClientConfig(identity, protocol string) *tls.Config {
	config := t.config.Clone()
	config.ServerName = identity
	config.NextProtos = []string{protocol}
	config.VerifyConnection = func(state tls.ConnectionState) error {
		names, err := VerifiedDNSNames(state, protocol)
		if err != nil {
			return err
		}
		if !slices.Contains(names, identity) {
			return fmt.Errorf("unexpected peer identity")
		}
		return nil
	}
	return config
}

// ServerConfig returns the mutual TLS settings for a peer transport.
func (t *PeerTLS) ServerConfig(protocol string) *tls.Config {
	config := t.config.Clone()
	config.NextProtos = []string{protocol}
	config.ClientAuth = tls.RequireAndVerifyClientCert
	return config
}

// ValidPeerIdentity reports whether name is a lowercase DNS peer identity.
func ValidPeerIdentity(name string) bool {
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

func VerifiedDNSNames(state tls.ConnectionState, protocol string) ([]string, error) {
	if state.NegotiatedProtocol != protocol || len(state.PeerCertificates) == 0 {
		return nil, fmt.Errorf("missing peer certificate or protocol")
	}
	names := slices.Clone(state.PeerCertificates[0].DNSNames)
	for i := range names {
		names[i] = strings.ToLower(names[i])
	}
	return names, nil
}

// peerConn closes the underlying socket immediately so a discarded connection
// cannot block on a TLS close notification.
type peerConn struct{ *tls.Conn }

func (c peerConn) Close() error { return c.NetConn().Close() }

func (t *PeerTLS) DialTLS(ctx context.Context, identity string, dial func() (net.Conn, error)) (net.Conn, error) {
	return Dial(ctx, func() (net.Conn, error) {
		raw, err := dial()
		if err != nil {
			return nil, err
		}
		conn := tls.Client(raw, t.ClientConfig(identity, StreamPeerProtocol))
		if err := conn.HandshakeContext(ctx); err != nil {
			raw.Close()
			return nil, err
		}
		return peerConn{conn}, nil
	})
}

func (t *PeerTLS) ServeTLS(ctx context.Context, listener net.Listener, slots chan struct{}, handshakeTimeout time.Duration, resolve func([]string) (string, error), handle func(context.Context, string, net.Conn)) error {
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	for {
		raw, err := Accept(ctx, listener)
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
				config := t.ServerConfig(StreamPeerProtocol)
				var identity string
				config.VerifyConnection = func(state tls.ConnectionState) error {
					names, err := VerifiedDNSNames(state, StreamPeerProtocol)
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

func ServeTLSRequests(idle time.Duration, handler PeerHandler) func(context.Context, string, net.Conn) {
	return func(ctx context.Context, peer string, conn net.Conn) {
		ServePeerConn(ctx, conn, idle, func(ctx context.Context, msg Message, send func(Message) error) error {
			return handler(ctx, peer, msg, send)
		})
	}
}
