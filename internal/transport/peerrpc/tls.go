package peerrpc

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"slices"
	"strings"
)

// peerTLS holds the shared peer credentials and trust roots.
type peerTLS struct {
	config *tls.Config
}

func loadPeerTLS(certificate, privateKey, ca string) (*peerTLS, error) {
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
	return &peerTLS{config: &tls.Config{
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{peerProtocol},
		Certificates: []tls.Certificate{cert},
		RootCAs:      roots,
		ClientCAs:    roots,
	}}, nil
}

func (t *peerTLS) clientConfig(identity, protocol string) *tls.Config {
	config := t.config.Clone()
	config.ServerName = identity
	config.NextProtos = []string{protocol}
	config.VerifyConnection = func(state tls.ConnectionState) error {
		names, err := verifiedDNSNames(state, protocol)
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

func verifiedDNSNames(state tls.ConnectionState, protocol string) ([]string, error) {
	if state.NegotiatedProtocol != protocol || len(state.PeerCertificates) == 0 {
		return nil, fmt.Errorf("missing peer certificate or protocol")
	}
	names := slices.Clone(state.PeerCertificates[0].DNSNames)
	for i := range names {
		names[i] = strings.ToLower(names[i])
	}
	return names, nil
}
