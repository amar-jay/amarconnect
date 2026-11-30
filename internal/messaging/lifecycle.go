package messaging

import (
	"context"
	"time"

	"github.com/amar-jay/amarconnect/internal/transport"
)

func (s *Broker) watchBroker(ctx context.Context, send func(transport.Message) error) error {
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
