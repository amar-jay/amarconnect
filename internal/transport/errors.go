package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/amar-jay/amarconnect/api/frame"
)

// ReplyError carries a machine-readable failure code and a diagnostic message.
type ReplyError struct {
	Code    frame.ErrorCode
	Message string
}

func (e *ReplyError) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Message) }

// CallError carries the delivery stage and underlying call failure.
type CallError struct {
	Outcome frame.CallOutcome
	Err     error
}

func (e *CallError) Error() string { return e.Err.Error() }
func (e *CallError) Unwrap() error { return e.Err }

func CallOutcomeOf(err error) frame.CallOutcome {
	if err == nil {
		return frame.CallOutcomeReplied
	}
	var call *CallError
	if errors.As(err, &call) {
		return call.Outcome
	}
	return frame.CallOutcomeUnknown
}

func ErrorCode(err error) frame.ErrorCode {
	var reply *ReplyError
	var network net.Error
	switch {
	case err == nil:
		return frame.ErrorCodeNone
	case errors.As(err, &reply):
		return reply.Code
	case errors.Is(err, context.DeadlineExceeded):
		return frame.ErrorCodeDeadlineExceeded
	case errors.Is(err, context.Canceled):
		return frame.ErrorCodeCanceled
	case errors.As(err, &network) && network.Timeout():
		return frame.ErrorCodeDeadlineExceeded
	case errors.As(err, &network), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return frame.ErrorCodeUnavailable
	default:
		return frame.ErrorCodeInternal
	}
}

// RetryUnavailable reruns a read or subscription after connection loss.
// A successful read or delivered update calls progress to reset the backoff.
func RetryUnavailable(ctx context.Context, attempt func(progress func()) error) error {
	const initial = 100 * time.Millisecond
	delay := initial
	for ctx.Err() == nil {
		err := attempt(func() { delay = initial })
		if ErrorCode(err) != frame.ErrorCodeUnavailable {
			return err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
			delay = min(delay*2, 2*time.Second)
		}
	}
	return ctx.Err()
}
