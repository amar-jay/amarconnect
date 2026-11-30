package peers

import (
	"context"

	"github.com/amar-jay/amarconnect/internal/transport"
)

// Transport exchanges unary messages with configured peers. Serve must pass
// only authenticated peer names to the handler. The gateway authorizes each
// request separately.
type Transport interface {
	Exchange(ctx context.Context, peer string, msg transport.Message) (transport.Message, error)
	Serve(ctx context.Context, handler transport.PeerHandler) error
	Close()
}
