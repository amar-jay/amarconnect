package peers

import (
	"context"
	"net"
	"sync"
	"time"

	"github.com/amar-jay/amarconnect/api/frame"
	"github.com/amar-jay/amarconnect/internal/transport"
)

const (
	defaultPerPeerLimit = 4
	perPeerWaitLimit    = 16
	poolIdle            = 15 * time.Second
)

type idleConn struct {
	conn  net.Conn
	since time.Time
	timer *time.Timer
}

type pool struct {
	mu      sync.Mutex
	inUse   chan struct{}
	waiting chan struct{}
	done    chan struct{}
	idle    []*idleConn
	closed  bool
}

type connectionPool struct {
	pools    map[string]*pool
	outbound chan struct{}
}

func newConnectionPool(peers map[string]Peer) *connectionPool {
	cp := &connectionPool{pools: make(map[string]*pool), outbound: make(chan struct{}, connectionLimit)}
	for name, peer := range peers {
		limit := peer.MaxConnections
		if limit == 0 {
			limit = defaultPerPeerLimit
		}
		cp.pools[name] = &pool{
			inUse:   make(chan struct{}, limit),
			waiting: make(chan struct{}, perPeerWaitLimit),
			done:    make(chan struct{}),
		}
	}
	return cp
}

func (p *pool) reserve(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-p.done:
		return &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "peer pool is closed"}
	case p.inUse <- struct{}{}:
		return nil
	default:
	}

	select {
	case p.waiting <- struct{}{}:
		defer func() { <-p.waiting }()
	default:
		return &transport.ReplyError{Code: frame.ErrorCodeResourceExhausted, Message: "peer request queue is full"}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.done:
		return &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "peer pool is closed"}
	case p.inUse <- struct{}{}:
		return nil
	}
}

func (g *connectionPool) acquire(ctx context.Context, name string, dial func(context.Context) (net.Conn, error)) (net.Conn, *pool, error) {
	p := g.pools[name]
	if err := p.reserve(ctx); err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		<-p.inUse
		return nil, nil, err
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
		if p.closed {
			p.mu.Unlock()
			continue
		}
		p.closed = true
		close(p.done)
		for _, entry := range p.idle {
			entry.timer.Stop()
			g.closeConnection(entry.conn)
		}
		p.idle = nil
		p.mu.Unlock()
	}
}
