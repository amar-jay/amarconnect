package transport

import (
	"context"
	"errors"
	"net"
	"sync"
	"syscall"
	"time"

	"github.com/amar-jay/amarconnect/api/frame"
)

type connectionBudgetKey struct{}

type connectionBudget struct {
	total   chan struct{}
	inbound chan struct{}
}

// WithConnectionBudget shares a connection limit across listeners and dialers
// using ctx. Inbound connections leave room for outbound work.
func WithConnectionBudget(ctx context.Context, total, inbound int) context.Context {
	return context.WithValue(ctx, connectionBudgetKey{}, &connectionBudget{
		total: make(chan struct{}, total), inbound: make(chan struct{}, inbound),
	})
}

func reserveConnection(ctx context.Context, inbound bool) (func(), error) {
	budget, _ := ctx.Value(connectionBudgetKey{}).(*connectionBudget)
	if budget == nil {
		return nil, nil
	}
	if inbound {
		select {
		case budget.inbound <- struct{}{}:
		default:
			return nil, connectionLimitError()
		}
	}
	select {
	case budget.total <- struct{}{}:
		return func() {
			<-budget.total
			if inbound {
				<-budget.inbound
			}
		}, nil
	default:
		if inbound {
			<-budget.inbound
		}
		return nil, connectionLimitError()
	}
}

// AdmitInbound reserves a slot for an accepted session.
func AdmitInbound(ctx context.Context) (func(), error) {
	release, err := reserveConnection(ctx, true)
	if err == nil && release == nil {
		release = func() {}
	}
	return release, err
}

func connectionLimitError() error {
	return &ReplyError{Code: frame.ErrorCodeResourceExhausted, Message: "connection budget exhausted"}
}

type budgetConn struct {
	net.Conn
	release func()
}

func (c *budgetConn) Close() error {
	err := c.Conn.Close()
	c.release()
	return err
}

// Dial reserves space before dialing and releases it when the connection closes.
func Dial(ctx context.Context, dial func() (net.Conn, error)) (net.Conn, error) {
	release, err := reserveConnection(ctx, false)
	if err != nil {
		return nil, err
	}
	conn, err := dial()
	if release == nil {
		return conn, err
	}
	if err != nil {
		release()
		return nil, err
	}
	return &budgetConn{Conn: conn, release: sync.OnceFunc(release)}, nil
}

// Accept waits through descriptor exhaustion and closes connections that
// exceed the shared inbound budget.
func Accept(ctx context.Context, listener net.Listener) (net.Conn, error) {
	for {
		conn, err := listener.Accept()
		if err == nil {
			release, err := reserveConnection(ctx, true)
			if err == nil {
				if release == nil {
					return conn, nil
				}
				return &budgetConn{Conn: conn, release: sync.OnceFunc(release)}, nil
			}
			conn.Close()
		} else if !errors.Is(err, syscall.EMFILE) && !errors.Is(err, syscall.ENFILE) {
			return nil, err
		}
		timer := time.NewTimer(acceptRetryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
