package messaging

import (
	"context"
	"time"

	"github.com/amar-jay/amarconnect/api/frame"
	"github.com/amar-jay/amarconnect/internal/transport"
)

func (s *Broker) watchBroker(ctx context.Context, send func(transport.Message) error) error {
	select {
	case s.lifecycle <- struct{}{}:
		defer func() { <-s.lifecycle }()
	default:
		return &transport.ReplyError{Code: frame.ErrorCodeResourceExhausted, Message: "broker watch limit reached"}
	}
	if err := send(transport.Message{}); err != nil {
		return err
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := send(transport.Message{}); err != nil {
				return err
			}
		}
	}
}
