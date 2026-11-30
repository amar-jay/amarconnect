package amarconnect

import (
	"context"
	"fmt"

	"github.com/amar-jay/amarconnect/internal/cliapp"
	"github.com/urfave/cli/v3"
)

// RunCommand runs a daemon command with signal cancellation and application
// logging. Pass its exit code to os.Exit from main.
func RunCommand(cmd *cli.Command, args []string) int { return cliapp.Run(cmd, args) }

// Operation binds a request handler to a service and operation name.
type Operation struct {
	service, name string
	handle        RequestHandler
}

// NewOperation creates a registration for a generated or custom handler.
func NewOperation(service, name string, handle RequestHandler) Operation {
	return Operation{service: service, name: name, handle: handle}
}

// ServiceHandler validates registrations and dispatches requests for service.
func ServiceHandler(service string, operations ...Operation) (RequestHandler, error) {
	if service == "" || len(operations) == 0 {
		return nil, fmt.Errorf("a service name and at least one operation are required")
	}
	handlers := make(map[string]RequestHandler, len(operations))
	for _, op := range operations {
		if op.service != service || op.name == "" || op.handle == nil {
			return nil, fmt.Errorf("invalid operation %q for service %q", op.name, service)
		}
		if _, exists := handlers[op.name]; exists {
			return nil, fmt.Errorf("duplicate operation %q for service %q", op.name, service)
		}
		handlers[op.name] = op.handle
	}
	return func(ctx context.Context, msg Message, reply func(Message) error) error {
		if msg.Kind != KindHandle || msg.Service != service {
			return &ReplyError{Code: ErrorCodeInvalidArgument, Message: "expected a request for " + service}
		}
		handler := handlers[msg.Operation]
		if handler == nil {
			return &ReplyError{Code: ErrorCodeUnsupported, Message: "unknown operation"}
		}
		return handler(ctx, msg, reply)
	}, nil
}
