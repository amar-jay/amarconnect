package amarconnect

import (
	"context"
	"errors"
	"time"
)

// StateUpdate contains a complete state value. Resync marks the initial value,
// a new connection, or recovery from stale state. Stale means the value is
// older than maxAge or the broker connection has ended.
type StateUpdate struct {
	Message Message
	Resync  bool
	Stale   bool
}

// WatchState is for consumers that need to keep a local copy of service-owned
// state current. It receives the latest snapshot and subsequent updates and
// reports when that copy goes stale. For a one-time read, use KindLatest or
// call the service's status operation instead. The callback runs serially.
// Under backpressure the broker can coalesce snapshots.
func WatchState(ctx context.Context, socket, topic string, maxAge time.Duration, update func(StateUpdate) error) error {
	if socket == "" || topic == "" || maxAge <= 0 || update == nil {
		return &ReplyError{Code: ErrorCodeInvalidArgument, Message: "socket, topic, positive max age, and update callback are required"}
	}
	err := RetryUnavailable(ctx, func(progress func()) (resultErr error) {
		return watchStateSession(ctx, socket, topic, maxAge, update, progress)
	})
	var callbackErr *stateCallbackError
	if errors.As(err, &callbackErr) {
		return callbackErr.err
	}
	return err
}

type stateCallbackError struct{ err error }

func (e *stateCallbackError) Error() string { return e.err.Error() }

func watchStateSession(ctx context.Context, socket, topic string, maxAge time.Duration, update func(StateUpdate) error, progress func()) (resultErr error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	conn, closeConn, err := Open(ctx, socket, Message{Kind: KindSubscribe, Topic: topic})
	if err != nil {
		return err
	}
	defer closeConn()

	type result struct {
		msg Message
		err error
	}
	received := make(chan result)
	go func() {
		for {
			msg, err := Reply(conn)
			select {
			case received <- result{msg, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	var prior Message
	var timer *time.Timer
	var expiry <-chan time.Time
	stale := false
	defer func() {
		if timer != nil {
			timer.Stop()
		}
		var callbackErr *stateCallbackError
		if prior.StatePublishedUnixNanos != 0 && !stale && !errors.As(resultErr, &callbackErr) {
			if err := update(StateUpdate{Message: prior, Stale: true}); err != nil {
				resultErr = &stateCallbackError{err}
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-expiry:
			expiry = nil
			stale = true
			if err := update(StateUpdate{Message: prior, Stale: true}); err != nil {
				return &stateCallbackError{err}
			}
		case next := <-received:
			if next.err != nil {
				return next.err
			}
			msg := next.msg
			if msg.Topic != topic || msg.StatePublishedUnixNanos <= 0 {
				return &ReplyError{Code: ErrorCodeInvalidArgument, Message: "topic does not carry state snapshots"}
			}
			progress()
			resync := stale || prior.StatePublishedUnixNanos == 0
			prior = msg
			remaining := time.Until(time.Unix(0, msg.StatePublishedUnixNanos).Add(maxAge))
			stale = remaining <= 0
			if timer != nil {
				timer.Stop()
			}
			expiry = nil
			if !stale {
				timer = time.NewTimer(remaining)
				expiry = timer.C
			}
			if err := update(StateUpdate{Message: msg, Resync: resync, Stale: stale}); err != nil {
				return &stateCallbackError{err}
			}
		}
	}
}
