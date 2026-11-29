package tcptls

import (
	"context"
	"net"
	"sync"
	"time"

	"amarconnect/api/frame"
	"amarconnect/internal/transport"
)

const (
	perPeerLimit = 4
	poolIdle     = 15 * time.Second
)

type idleConn struct {
	conn  net.Conn
	since time.Time
	timer *time.Timer
}

type pool struct {
	mu     sync.Mutex
	inUse  chan struct{}
	idle   []*idleConn
	closed bool
}

type connectionPool struct {
	pools    map[string]*pool
	outbound chan struct{}
}

func newConnectionPool(peers map[string]PeerEndpoint) *connectionPool {
	cp := &connectionPool{pools: make(map[string]*pool), outbound: make(chan struct{}, connectionLimit)}
	for name := range peers {
		cp.pools[name] = &pool{inUse: make(chan struct{}, perPeerLimit)}
	}
	return cp
}

func (g *connectionPool) acquire(ctx context.Context, name string, dial func(context.Context) (net.Conn, error)) (net.Conn, *pool, error) {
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
		return nil, nil, &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "peer pool is closed"}
	}
	select {
	case g.outbound <- struct{}{}:
	default:
		<-p.inUse
		return nil, nil, &transport.ReplyError{Code: frame.ErrorCodeResourceExhausted, Message: "outbound peer connection limit reached"}
	}
	conn, err := dial(ctx)
	if err != nil {
		<-g.outbound
		<-p.inUse
		return nil, nil, err
	}
	return conn, p, nil
}

func (g *connectionPool) release(p *pool, conn net.Conn, reusable bool) {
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

func (g *connectionPool) closeConnection(conn net.Conn) {
	conn.Close()
	<-g.outbound
}

// close releases idle connections and prevents active ones from being pooled again.
func (g *connectionPool) close() {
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
