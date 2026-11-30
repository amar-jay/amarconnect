package main

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sync/atomic"
	"time"

	"tailscale.com/derp"
	"tailscale.com/derp/derpserver"
	"tailscale.com/types/key"
	"tailscale.com/types/logger"
)

type nodeSet map[key.NodePublic]struct{}

type admissionPolicy struct {
	allowed     atomic.Pointer[nodeSet]
	reloads     atomic.Uint64
	revocations atomic.Uint64
}

func (p *admissionPolicy) allows(node key.NodePublic) bool {
	_, ok := (*p.allowed.Load())[node]
	return ok
}

func (p *admissionPolicy) run(ctx context.Context, relay *derpserver.Server, path string, reloads <-chan os.Signal) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// DERP's mesh protocol provides an authenticated, per-node disconnect.
	// Keep the control connection inside the process.
	server, control := net.Pipe()
	defer control.Close()
	stop := context.AfterFunc(ctx, func() { control.Close() })
	defer stop()
	setup := time.AfterFunc(5*time.Second, func() { control.Close() })
	defer setup.Stop()
	go relay.Accept(ctx, server, buffered(server), "127.0.0.1:0")
	client, err := derp.NewClient(key.NewNode(), control, buffered(control), logger.Discard,
		derp.MeshKey(relay.MeshKey()), derp.AppName("amarconnect-admission"))
	if err != nil {
		return fmt.Errorf("connect local DERP control: %w", err)
	}
	first, err := client.Recv()
	if err != nil {
		return fmt.Errorf("authenticate local DERP control: %w", err)
	}
	if _, ok := first.(derp.ServerInfoMessage); !ok {
		return fmt.Errorf("unexpected local DERP control greeting %T", first)
	}
	if err := client.WatchConnectionChanges(); err != nil {
		return fmt.Errorf("subscribe to local DERP sessions: %w", err)
	}
	setup.Stop()

	events := make(chan derp.ReceivedMessage)
	readErr := make(chan error, 1)
	go readControl(ctx, client, events, readErr)
	connected := make(nodeSet)
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-readErr:
			return err
		case event := <-events:
			switch m := event.(type) {
			case derp.PeerPresentMessage:
				if m.Flags&derp.PeerPresentIsMeshPeer != 0 {
					continue
				}
				connected[m.Key] = struct{}{}
				// An admission accepted just before reload can register after
				// the initial sweep. Apply the current policy to it here.
				if !p.allows(m.Key) {
					if err := p.revoke(control, client, m.Key); err != nil {
						return err
					}
				}
			case derp.PeerGoneMessage:
				delete(connected, m.Peer)
			}
		case <-reloads:
			if err := p.reload(path); err != nil {
				slog.Warn("DERP allowlist reload rejected", "error", err)
				continue
			}
			for node := range connected {
				if !p.allows(node) {
					if err := p.revoke(control, client, node); err != nil {
						return err
					}
				}
			}
			p.reloads.Add(1)
			slog.Info("DERP allowlist reloaded", "nodes", len(*p.allowed.Load()))
		}
	}
}

func (p *admissionPolicy) reload(path string) error {
	cfg, err := decodeConfig(path)
	if err != nil {
		return err
	}
	allowed, err := parseAllowedNodes(cfg.AllowNodes)
	if err != nil {
		return err
	}
	p.allowed.Store(&allowed)
	return nil
}

func (p *admissionPolicy) revoke(conn net.Conn, control *derp.Client, node key.NodePublic) error {
	conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer conn.SetWriteDeadline(time.Time{})
	if err := control.ClosePeer(node); err != nil {
		return fmt.Errorf("close revoked DERP node %v: %w", node, err)
	}
	p.revocations.Add(1)
	slog.Info("DERP node revoked", "node", node)
	return nil
}

func readControl(ctx context.Context, control *derp.Client, events chan<- derp.ReceivedMessage, result chan<- error) {
	for {
		message, err := control.Recv()
		if err != nil {
			result <- fmt.Errorf("read local DERP control: %w", err)
			return
		}
		switch message.(type) {
		case derp.PeerPresentMessage, derp.PeerGoneMessage:
			select {
			case events <- message:
			case <-ctx.Done():
				return
			}
		}
	}
}

func buffered(conn net.Conn) *bufio.ReadWriter {
	return bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
}
