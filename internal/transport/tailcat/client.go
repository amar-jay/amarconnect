package tailcat

import (
	"context"
	"net"
	"sync"
	"time"

	"github.com/tailscale/tailcat"
)

const (
	warmDialProbe = 500 * time.Millisecond
	recoveryTime  = time.Second
)

// managedClient can restart the WireGuard state of an idle client while
// keeping its provisioned Tailcat identity and current DERP map.
type managedClient struct {
	mu      sync.Mutex
	client  *tailcat.Client
	warm    bool
	dials   int
	streams int
	ready   chan struct{} // non-nil while in-progress dials finish before a restart
}

func (c *managedClient) dial(ctx context.Context, port uint16) (net.Conn, error) {
	client, warm, err := c.beginDial(ctx)
	if err != nil {
		return nil, err
	}
	deadline, hasDeadline := ctx.Deadline()
	if !warm || (hasDeadline && time.Until(deadline) <= warmDialProbe+recoveryTime) {
		conn, err := client.DialTCPPort(ctx, port)
		return c.finishDial(conn, err, warm && err != nil && ctx.Err() == context.DeadlineExceeded), err
	}

	probe, cancel := context.WithTimeout(ctx, warmDialProbe)
	conn, err := client.DialTCPPort(probe, port)
	stalled := err != nil && probe.Err() == context.DeadlineExceeded && ctx.Err() == nil
	cancel()
	conn = c.finishDial(conn, err, stalled)
	if !stalled {
		return conn, err
	}

	// All of this work precedes the broker's TLS handshake and RPC.
	client, warm, err = c.beginDial(ctx)
	if err != nil {
		return nil, err
	}
	conn, err = client.DialTCPPort(ctx, port)
	return c.finishDial(conn, err, warm && err != nil && ctx.Err() == context.DeadlineExceeded), err
}

func (c *managedClient) beginDial(ctx context.Context) (*tailcat.Client, bool, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		c.mu.Lock()
		ready := c.ready
		if ready == nil {
			c.dials++
			client, warm := c.client, c.warm
			c.mu.Unlock()
			return client, warm, nil
		}
		c.mu.Unlock()
		select {
		case <-ready:
		case <-ctx.Done():
			return nil, false, ctx.Err()
		}
	}
}

func (c *managedClient) finishDial(conn net.Conn, err error, stalled bool) net.Conn {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dials--
	// The netstack can return a typed nil connection on failure.
	if err == nil {
		c.warm = true
		c.streams++
		// A successful connection confirms the shared tunnel still works.
		if c.ready != nil {
			close(c.ready)
			c.ready = nil
		}
		return &managedConn{Conn: conn, release: sync.OnceFunc(func() {
			c.mu.Lock()
			c.streams--
			c.mu.Unlock()
		})}
	}
	if stalled && c.streams == 0 && c.ready == nil {
		c.ready = make(chan struct{})
	}
	if c.ready != nil && c.dials == 0 {
		// Close first. Two clients using the same public key on one relay
		// compete for incoming packets.
		old := c.client
		old.Close()
		c.client = &tailcat.Client{
			Key: old.Key, Server: old.Server, Logf: old.Logf,
			DERPMapURL: old.DERPMapURL, DERPMapCache: old.DERPMapCache,
		}
		c.warm = false
		close(c.ready)
		c.ready = nil
	}
	return nil
}

type managedConn struct {
	net.Conn
	release func()
}

func (c *managedConn) Close() error {
	err := c.Conn.Close()
	c.release()
	return err
}
