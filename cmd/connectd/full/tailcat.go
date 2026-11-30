package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"amarconnect/internal/peers"
	"amarconnect/internal/transport/peerrpc"
	"github.com/tailscale/tailcat"
	"tailscale.com/types/key"
)

type tailcatPeer struct {
	client *tailcat.Client
	port   uint16
}

type tailcatTransport struct {
	mu     sync.RWMutex
	closed bool
	server *tailcat.Server
	port   uint16
	peers  map[string]tailcatPeer
}

func newTailcat(cfg peers.Config, dir string) (peerrpc.Tailcat, error) {
	settings := cfg.Tailcat
	if settings == nil {
		return nil, errors.New("Tailcat peers require a [network.tailcat] table")
	}
	if (settings.ServerKeyFile == "") != (settings.ListenPort == 0) {
		return nil, errors.New("Tailcat requires server_key_file and listen_port together")
	}
	var clientKey key.NodePrivate
	if settings.ClientKeyFile != "" {
		identity, err := readIdentity(dir, settings.ClientKeyFile)
		if err != nil {
			return nil, fmt.Errorf("Tailcat client identity: %w", err)
		}
		clientKey = identity.Private
	}
	backend := &tailcatTransport{port: settings.ListenPort, peers: make(map[string]tailcatPeer)}
	allowed := make(map[key.NodePublic]bool)
	for name, peer := range cfg.Peers {
		if peer.TailcatNodeKey != "" {
			var public key.NodePublic
			if err := public.UnmarshalText([]byte(peer.TailcatNodeKey)); err != nil || public.IsZero() {
				return nil, fmt.Errorf("peer %q: invalid Tailcat node key", name)
			}
			allowed[public] = true
		}
		if peer.TailcatAddrFile == "" && peer.TailcatPort == 0 {
			continue
		}
		if peer.TailcatAddrFile == "" || peer.TailcatPort == 0 || clientKey.IsZero() {
			return nil, fmt.Errorf("peer %q: Tailcat requires tailcat_addr_file, tailcat_port, and client_key_file", name)
		}
		data, err := readPrivateFile(dir, peer.TailcatAddrFile)
		if err != nil {
			return nil, fmt.Errorf("peer %q: Tailcat address file: %w", name, err)
		}
		address := tailcat.Addr(strings.TrimSpace(string(data)))
		if _, err := tailcat.ParseAddr(address); err != nil {
			return nil, fmt.Errorf("peer %q: invalid Tailcat address file", name)
		}
		backend.peers[name] = tailcatPeer{
			client: &tailcat.Client{Server: address, Key: clientKey, Logf: discardTailcatLog},
			port:   peer.TailcatPort,
		}
	}
	if settings.ListenPort == 0 {
		if len(allowed) != 0 {
			return nil, errors.New("Tailcat node keys require a Tailcat listener")
		}
		return backend, nil
	}
	if len(allowed) == 0 {
		return nil, errors.New("Tailcat listener requires at least one peer tailcat_node_key")
	}

	identity, err := readIdentity(dir, settings.ServerKeyFile)
	if err != nil {
		return nil, fmt.Errorf("Tailcat server identity: %w", err)
	}
	info := identity.Public
	if info.PresharedKey.IsZero() || len(info.Region) > 1 ||
		(len(info.Region) == 0 && info.RegionID <= 0) ||
		(len(info.Region) == 1 && (info.Region[0] == nil || len(info.Region[0].Nodes) == 0)) {
		return nil, errors.New("Tailcat server identity requires a pre-shared key and a fixed DERP region")
	}
	backend.server = &tailcat.Server{
		Key: identity.Private, PresharedKey: info.PresharedKey, Hybrid: info.Hybrid,
		RegionID: info.RegionID, Logf: discardTailcatLog,
		AllowClient: func(public key.NodePublic) bool { return allowed[public] },
	}
	if len(info.Region) == 1 {
		backend.server.Region = info.Region[0]
	}
	return backend, nil
}

func discardTailcatLog(string, ...any) {}

func readPrivateFile(dir, path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > 64<<10 {
		return nil, errors.New("expected a private regular file (0600 or stricter, at most 64 KiB)")
	}
	return io.ReadAll(io.LimitReader(file, 64<<10))
}

func readIdentity(dir, path string) (tailcat.PrivateKey, error) {
	var identity tailcat.PrivateKey
	data, err := readPrivateFile(dir, path)
	if err != nil {
		return identity, err
	}
	if err := json.Unmarshal(data, &identity); err != nil || identity.Private.IsZero() {
		return identity, errors.New("invalid Tailcat private identity")
	}
	return identity, nil
}

func (t *tailcatTransport) Listen(ctx context.Context) (net.Listener, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.closed {
		return nil, net.ErrClosed
	}
	if t.server == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	listener, err := t.server.Listen(ctx, "tcp", ":"+strconv.Itoa(int(t.port)))
	if err != nil {
		return nil, errors.New("Tailcat listener could not start")
	}
	return listener, nil
}

func (t *tailcatTransport) Dial(ctx context.Context, name string) (net.Conn, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.closed {
		return nil, net.ErrClosed
	}
	peer, ok := t.peers[name]
	if !ok {
		return nil, errors.New("Tailcat peer is not configured")
	}
	return peer.client.DialTCPPort(ctx, peer.port)
}

func (t *tailcatTransport) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.closed = true
	if t.server != nil {
		t.server.Close()
	}
	for _, peer := range t.peers {
		peer.client.Close()
	}
}
