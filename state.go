package amarconnect

import (
	"context"
	"fmt"
	"time"
)

// MaintainState is for the service that owns the state. It publishes a complete
// snapshot immediately, on change
// notifications, on broker reconnect, and at each refresh interval. Regular refreshes refill the
// broker's in-memory topic cache after a restart. Pass nil for changes to
// refresh on a timer only. A closed changes channel disables notifications.
//
// Snapshot must return a typed payload and should respect its context. Calls
// to snapshot are serial. Temporary broker failures are retried with a fresh
// snapshot at the next refresh or notification. MaintainState returns on
// cancellation, snapshot failure, or a permanent publication error.
func MaintainState(
	ctx context.Context,
	socket, topic string,
	refresh time.Duration,
	changes <-chan struct{},
	snapshot func(context.Context) (Message, error),
) error {
	if socket == "" || topic == "" || refresh <= 0 || snapshot == nil {
		return &ReplyError{Code: ErrorCodeInvalidArgument, Message: "socket, topic, positive refresh interval, and snapshot callback are required"}
	}
	ctx, cancelWatch := context.WithCancel(ctx)
	defer cancelWatch()
	ready := make(chan struct{}, 1)
	go func() {
		// Refresh remains available for brokers without readiness watches.
		_ = WatchBroker(ctx, socket, func(connected bool) {
			if connected {
				select {
				case ready <- struct{}{}:
				default:
				}
			}
		})
	}()
	ticker := time.NewTicker(refresh)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		msg, err := snapshot(ctx)
		if err != nil {
			return fmt.Errorf("snapshot %q: %w", topic, err)
		}
		if len(msg.Payload) == 0 {
			return &ReplyError{Code: ErrorCodeInvalidArgument, Message: "state snapshot requires a typed payload"}
		}
		publishCtx, cancel := context.WithTimeout(ctx, time.Second)
		_, err = Exchange(publishCtx, socket, Message{
			Kind: KindPublish, Topic: topic, Payload: msg.Payload, PayloadType: msg.PayloadType,
			StatePublishedUnixNanos: time.Now().UnixNano(),
		})
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch CodeOf(err) {
		case ErrorCodeNone, ErrorCodeUnavailable, ErrorCodeDeadlineExceeded, ErrorCodeRateLimited:
		default:
			return fmt.Errorf("publish state %q: %w", topic, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		case <-ready:
		case _, ok := <-changes:
			if !ok {
				changes = nil
			}
		}
	}
}
