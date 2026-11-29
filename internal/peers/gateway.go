// Package peers authenticates and authorizes broker-to-broker reads.
package peers

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"amarconnect/api/frame"
	"amarconnect/internal/transport"
)

const (
	protocol        = "amarconnect/1"
	timeout         = 5 * time.Second
	connectionLimit = 32
)

type Config struct {
	Listen      string          `toml:"listen"`
	Certificate string          `toml:"certificate"`
	PrivateKey  string          `toml:"private_key"`
	CA          string          `toml:"ca"`
	Peers       map[string]Peer `toml:"peers"`
}

type Peer struct {
	Address     string   `toml:"address"`
	Identity    string   `toml:"identity"`
	AllowCalls  []string `toml:"allow_calls"`
	AllowTopics []string `toml:"allow_topics"`
}

type Gateway struct {
	config            Config
	tls               *tls.Config
	inbound, outbound chan struct{}
}

func New(config Config, dir string) (*Gateway, error) {
	path := func(name string) string {
		if filepath.IsAbs(name) || name == "" {
			return name
		}
		return filepath.Join(dir, name)
	}
	cert, err := tls.LoadX509KeyPair(path(config.Certificate), path(config.PrivateKey))
	if err != nil {
		return nil, fmt.Errorf("load network certificate: %w", err)
	}
	pem, err := os.ReadFile(path(config.CA))
	if err != nil {
		return nil, fmt.Errorf("load network CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("network CA contains no certificates")
	}
	identities := make(map[string]bool)
	for name, peer := range config.Peers {
		if name == "" || !validIdentity(peer.Identity) || identities[peer.Identity] {
			return nil, fmt.Errorf("peer %q requires a unique lowercase DNS identity", name)
		}
		identities[peer.Identity] = true
		if peer.Address != "" {
			host, port, err := net.SplitHostPort(peer.Address)
			if err != nil || host == "" || port == "" {
				return nil, fmt.Errorf("peer %q requires a host:port address", name)
			}
		}
		for _, call := range peer.AllowCalls {
			service, operation, ok := strings.Cut(call, "/")
			if !ok || service == "" || operation == "" || strings.Contains(operation, "/") {
				return nil, fmt.Errorf("peer %q: allow_calls entries must use service/operation", name)
			}
		}
	}
	return &Gateway{
		config:  config,
		tls:     &tls.Config{MinVersion: tls.VersionTLS13, NextProtos: []string{protocol}, Certificates: []tls.Certificate{cert}, RootCAs: roots, ClientCAs: roots},
		inbound: make(chan struct{}, connectionLimit), outbound: make(chan struct{}, connectionLimit),
	}, nil
}

func failure(code frame.ErrorCode, message string) *transport.ReplyError {
	return &transport.ReplyError{Code: code, Message: message}
}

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

func validateRead(msg transport.Message) error {
	if msg.Kind != frame.KindCall && msg.Kind != frame.KindLatest {
		return failure(frame.ErrorCodeUnsupported, "peer routes support only calls and latest reads")
	}
	if len(msg.Payload) != 0 || msg.PayloadType != "" || msg.Error != "" || msg.ErrorCode != frame.ErrorCodeNone {
		return failure(frame.ErrorCodeInvalidArgument, "peer reads must not carry a payload or reply fields")
	}
	switch msg.Kind {
	case frame.KindCall:
		if msg.Service == "" || msg.Operation == "" || msg.Topic != "" ||
			strings.Contains(msg.Service, "/") || strings.Contains(msg.Operation, "/") {
			return failure(frame.ErrorCodeInvalidArgument, "peer call requires a service and operation")
		}
	case frame.KindLatest:
		if msg.Topic == "" || len(msg.Topic) > 128 || msg.Service != "" || msg.Operation != "" {
			return failure(frame.ErrorCodeInvalidArgument, "peer latest read requires a topic")
		}
	}
	return nil
}

// Peer replies preserve failure codes without exposing provider diagnostics.
func publicReadError(err error) error {
	code := transport.ErrorCode(err)
	var message string
	switch code {
	case frame.ErrorCodeInvalidArgument:
		message = "invalid remote read"
	case frame.ErrorCodeNotFound:
		message = "remote service or value not found"
	case frame.ErrorCodeUnavailable:
		message = "remote service unavailable"
	case frame.ErrorCodeDeadlineExceeded:
		message = "remote read deadline exceeded"
	case frame.ErrorCodeCanceled:
		message = "remote read canceled"
	case frame.ErrorCodePermissionDenied:
		message = "remote read not authorized"
	case frame.ErrorCodeUnsupported:
		message = "remote operation unsupported"
	case frame.ErrorCodeResourceExhausted, frame.ErrorCodeRateLimited:
		message = "remote read capacity exceeded"
	default:
		code, message = frame.ErrorCodeInternal, "remote read failed"
	}
	return failure(code, message)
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
	select {
	case g.outbound <- struct{}{}:
		defer func() { <-g.outbound }()
	default:
		return reply, failure(frame.ErrorCodeResourceExhausted, "outbound peer connection limit reached")
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	config := g.tls.Clone()
	config.ServerName = peer.Identity
	config.VerifyConnection = func(state tls.ConnectionState) error {
		if state.NegotiatedProtocol != protocol || len(state.PeerCertificates) == 0 || !hasIdentity(state.PeerCertificates[0], peer.Identity) {
			return fmt.Errorf("unexpected peer identity or protocol")
		}
		return nil
	}
	conn, err := (&tls.Dialer{Config: config}).DialContext(ctx, "tcp", peer.Address)
	if err != nil {
		if ctx.Err() != nil {
			return reply, ctx.Err()
		}
		return reply, failure(frame.ErrorCodeUnavailable, "peer TLS connection failed")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	msg.Peer = ""
	reply, err = transport.ExchangePeer(ctx, conn, msg)
	var remoteError *transport.ReplyError
	if !errors.As(err, &remoteError) && transport.ErrorCode(err) == frame.ErrorCodeInternal {
		return transport.Message{}, failure(frame.ErrorCodeUnavailable, "peer exchange failed")
	}
	return reply, err
}

func hasIdentity(cert *x509.Certificate, identity string) bool {
	return slices.ContainsFunc(cert.DNSNames, func(name string) bool { return strings.ToLower(name) == identity })
}

func (g *Gateway) identify(state tls.ConnectionState) (string, error) {
	if state.NegotiatedProtocol != protocol || len(state.PeerCertificates) == 0 {
		return "", fmt.Errorf("missing peer certificate or protocol")
	}
	var matched string
	for name, peer := range g.config.Peers {
		if !hasIdentity(state.PeerCertificates[0], peer.Identity) {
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
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", g.config.Listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	config := g.tls.Clone()
	config.ClientAuth = tls.RequireAndVerifyClientCert
	config.VerifyConnection = func(state tls.ConnectionState) error {
		_, err := g.identify(state)
		return err
	}
	slog.Info("peer listener ready", "address", listener.Addr())
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case g.inbound <- struct{}{}:
			go g.serveConnection(ctx, conn, config, local)
		default:
			conn.Close()
		}
	}
}

func (g *Gateway) serveConnection(ctx context.Context, raw net.Conn, config *tls.Config, local func(context.Context, transport.Message, func(transport.Message) error) error) {
	defer func() { <-g.inbound }()
	defer raw.Close()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn := tls.Server(raw, config)
	if err := conn.HandshakeContext(ctx); err != nil {
		slog.Warn("peer handshake rejected", "code", frame.ErrorCodePermissionDenied)
		return
	}
	name, err := g.identify(conn.ConnectionState())
	if err != nil {
		return
	}
	peer := g.config.Peers[name]
	transport.ServePeerConn(ctx, conn, func(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
		allowed := msg.Peer == "" && validateRead(msg) == nil
		if allowed {
			switch msg.Kind {
			case frame.KindCall:
				allowed = slices.Contains(peer.AllowCalls, msg.Service+"/"+msg.Operation)
			case frame.KindLatest:
				allowed = slices.Contains(peer.AllowTopics, msg.Topic)
			}
		}
		if !allowed {
			slog.Warn("peer request denied", "peer", name, "code", frame.ErrorCodePermissionDenied)
			return failure(frame.ErrorCodePermissionDenied, "peer request not authorized")
		}
		err := local(ctx, msg, send)
		if err != nil {
			slog.Warn("peer read failed", "peer", name, "code", transport.ErrorCode(err))
		}
		if err != nil {
			return publicReadError(err)
		}
		return nil
	})
}
