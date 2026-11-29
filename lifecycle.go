package amarconnect

import (
	"context"
	"time"
)

// WatchBroker reports a ready broker after an acknowledgement. It reports
// false when that session ends, including on cancellation, then reconnects
// after temporary failures. The callback runs serially and should return
// promptly. Broker readiness does not imply that all providers are online.
func WatchBroker(ctx context.Context, socket string, onReady func(bool)) error {
	if socket == "" || onReady == nil {
		return &ReplyError{Code: ErrorCodeInvalidArgument, Message: "socket and readiness callback are required"}
	}
	return RetryUnavailable(ctx, func(progress func()) error {
		err := watchBrokerSession(ctx, socket, onReady, progress)
		switch CodeOf(err) {
		case ErrorCodeDeadlineExceeded, ErrorCodeResourceExhausted:
			return &ReplyError{Code: ErrorCodeUnavailable, Message: "broker watch temporarily unavailable"}
		default:
			return err
		}
	})
}

func watchBrokerSession(ctx context.Context, socket string, onReady func(bool), progress func()) error {
	conn, closeConn, err := Open(ctx, socket, Message{Kind: KindWatchBroker})
	if err != nil {
		return err
	}
	defer closeConn()
	ready := false
	defer func() {
		if ready {
			onReady(false)
		}
	}()
	for ctx.Err() == nil {
		deadline := time.Now().Add(6 * time.Second)
		if until, ok := ctx.Deadline(); ok && until.Before(deadline) {
			deadline = until
		}
		if err := conn.SetReadDeadline(deadline); err != nil {
			return err
		}
		msg, err := Reply(conn)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if len(msg.Payload) != 0 || msg.Topic != "" {
			return &ReplyError{Code: ErrorCodeInvalidArgument, Message: "invalid broker readiness frame"}
		}
		if !ready {
			ready = true
			progress()
			onReady(true)
		}
	}
	return ctx.Err()
}
