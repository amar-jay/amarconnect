package peers

import (
	"context"
	"crypto/tls"
	"fmt"
	"sync"
	"time"

	"amarconnect/api/frame"
)

const (
	perPeerLimit = 4
	poolIdle     = 15 * time.Second
	serverIdle   = 30 * time.Second
)

type idleConn struct {
	conn  *tls.Conn
	since time.Time
	timer *time.Timer
}

type pool struct {
	mu     sync.Mutex
	inUse  chan struct{}
	idle   []*idleConn
	closed bool
}

func (g *Gateway) acquire(ctx context.Context, name string, peer Peer) (*tls.Conn, *pool, error) {
	p := g.pools[name]
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	select {
	case p.inUse <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	p.mu.Lock()
	for len(p.idle) > 0 {
		last := len(p.idle) - 1
		entry := p.idle[last]
		p.idle[last] = nil
		p.idle = p.idle[:last]
		entry.timer.Stop()
		if time.Since(entry.since) < poolIdle {
			p.mu.Unlock()
			return entry.conn, p, nil
		}
		g.closeConnection(entry.conn)
	}
	closed := p.closed
	p.mu.Unlock()
	if closed {
		<-p.inUse
		return nil, nil, failure(frame.ErrorCodeUnavailable, "peer pool is closed")
	}
	select {
	case g.outbound <- struct{}{}:
	default:
		<-p.inUse
		return nil, nil, failure(frame.ErrorCodeResourceExhausted, "outbound peer connection limit reached")
	}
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
		<-g.outbound
		<-p.inUse
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, failure(frame.ErrorCodeUnavailable, "peer TLS connection failed")
	}
	return conn.(*tls.Conn), p, nil
}

func (g *Gateway) release(p *pool, conn *tls.Conn, reusable bool) {
	defer func() { <-p.inUse }()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !reusable || p.closed {
		g.closeConnection(conn)
		return
	}
	entry := &idleConn{conn: conn, since: time.Now()}
	p.idle = append(p.idle, entry)
	entry.timer = time.AfterFunc(poolIdle, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		for i, candidate := range p.idle {
			if candidate == entry {
				copy(p.idle[i:], p.idle[i+1:])
				p.idle[len(p.idle)-1] = nil
				p.idle = p.idle[:len(p.idle)-1]
				g.closeConnection(entry.conn)
				return
			}
		}
	})
}

func (g *Gateway) closeConnection(conn *tls.Conn) {
	conn.NetConn().Close()
	<-g.outbound
}

// Close releases idle connections and prevents active ones from being pooled again.
func (g *Gateway) Close() {
	for _, p := range g.pools {
		p.mu.Lock()
		p.closed = true
		for _, entry := range p.idle {
			entry.timer.Stop()
			g.closeConnection(entry.conn)
		}
		p.idle = nil
		p.mu.Unlock()
	}
}
