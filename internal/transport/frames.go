package transport

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/amar-jay/amarconnect/api/frame"
)

type frameBudgetKey struct{}
type frameScopeKey struct{}

type frameBudget struct {
	limit int64
	used  atomic.Int64
}

type frameScope struct {
	budget *frameBudget
	mu     sync.Mutex
	bytes  int64
	closed bool
}

// WithFrameBudget limits the total bytes reserved by incoming frame buffers.
func WithFrameBudget(ctx context.Context, bytes int64) context.Context {
	return context.WithValue(ctx, frameBudgetKey{}, &frameBudget{limit: bytes})
}

func beginFrameScope(ctx context.Context) (context.Context, func()) {
	budget, _ := ctx.Value(frameBudgetKey{}).(*frameBudget)
	if budget == nil {
		return ctx, func() {}
	}
	scope := &frameScope{budget: budget}
	return context.WithValue(ctx, frameScopeKey{}, scope), func() {
		scope.mu.Lock()
		defer scope.mu.Unlock()
		if !scope.closed {
			scope.closed = true
			scope.budget.used.Add(-scope.bytes)
		}
	}
}

func reserveFrame(ctx context.Context, size int64) error {
	scope, _ := ctx.Value(frameScopeKey{}).(*frameScope)
	if scope == nil {
		return nil
	}
	scope.mu.Lock()
	defer scope.mu.Unlock()
	if scope.closed {
		return context.Canceled
	}
	budget := scope.budget
	for {
		used := budget.used.Load()
		if size > budget.limit-used {
			return &ReplyError{Code: frame.ErrorCodeResourceExhausted, Message: "frame memory budget exhausted"}
		}
		if budget.used.CompareAndSwap(used, used+size) {
			scope.bytes += size
			return nil
		}
	}
}
