package amarconnect

import (
	"context"
	"io"
	"net"

	"github.com/amar-jay/amarconnect/api/frame"
	"github.com/amar-jay/amarconnect/internal/transport"
)

// Message is the envelope used by generated messaging bindings.
type Message = transport.Message

// ReplyError carries a machine-readable messaging error.
type ReplyError = transport.ReplyError

func ValidatePayloadType(payload []byte, kind string) error {
	return transport.ValidatePayloadType(payload, kind)
}

func Exchange(ctx context.Context, socket string, msg Message) (Message, error) {
	return transport.Exchange(ctx, socket, msg)
}

// ExchangeCall sends a single call. An error exposes its delivery stage through
// CallOutcomeOf and the existing messaging code through CodeOf.
func ExchangeCall(ctx context.Context, socket string, msg Message) (Message, error) {
	return transport.ExchangeCall(ctx, socket, msg)
}

// CallOutcome describes what is known about delivery and the reply.
type CallOutcome = frame.CallOutcome

// CallError records a failed call's outcome and underlying error.
type CallError = transport.CallError

const (
	CallOutcomeUnknown       = frame.CallOutcomeUnknown
	CallOutcomeNotDispatched = frame.CallOutcomeNotDispatched
	CallOutcomeReplied       = frame.CallOutcomeReplied
)

// CallOutcomeOf reports the delivery stage. A nil error means the call received
// a reply. Older brokers can leave the outcome unknown on a failed call.
func CallOutcomeOf(err error) CallOutcome { return transport.CallOutcomeOf(err) }

func Open(ctx context.Context, socket string, msg Message) (net.Conn, func(), error) {
	return transport.Open(ctx, socket, msg)
}

func Reply(r io.Reader) (Message, error) { return transport.Reply(r) }

func Serve(ctx context.Context, listener net.Listener, handle func(context.Context, Message, func(Message) error) error) error {
	return transport.Serve(ctx, listener, handle)
}

// ServeUnix loads project.toml and serves the named service on its configured
// Unix socket. The socket is removed when serving ends.
func ServeUnix(ctx context.Context, service string, handle func(context.Context, Message, func(Message) error) error) error {
	return ServeUnixConfigured(ctx, service, UnixServeOptions{}, func(context.Context, ProjectSockets) RequestHandler {
		return handle
	})
}

// RequestHandler handles a message and sends its reply.
type RequestHandler func(context.Context, Message, func(Message) error) error

// UnixServeOptions overrides configuration for a single service process.
type UnixServeOptions struct {
	ConfigPath, ServiceSocket, BrokerSocket string
}

// ServeUnixConfigured loads project configuration and binds the service socket
// before calling setup. The setup context ends when serving stops.
func ServeUnixConfigured(ctx context.Context, service string, options UnixServeOptions, setup func(context.Context, ProjectSockets) RequestHandler) error {
	configPath := options.ConfigPath
	if configPath == "" {
		configPath = "project.toml"
	}
	sockets, err := LoadProjectSockets(configPath)
	if err != nil {
		return err
	}
	if options.ServiceSocket != "" {
		if sockets.Services == nil {
			sockets.Services = make(map[string]string)
		}
		sockets.Services[service] = options.ServiceSocket
	}
	if options.BrokerSocket != "" {
		sockets.Socket = options.BrokerSocket
	}
	if err := sockets.Validate(); err != nil {
		return err
	}
	path, err := sockets.ServiceSocket(service)
	if err != nil {
		return err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	return Serve(ctx, listener, setup(ctx, sockets))
}

// Kind identifies an envelope operation.
type Kind = frame.Kind

// ErrorCode identifies a messaging failure.
type ErrorCode = frame.ErrorCode

const (
	KindUnknown                = frame.KindUnknown
	KindCall                   = frame.KindCall
	KindPublish                = frame.KindPublish
	KindSubscribe              = frame.KindSubscribe
	KindLatest                 = frame.KindLatest
	KindHandle                 = frame.KindHandle
	KindReply                  = frame.KindReply
	KindWatchBroker            = frame.KindWatchBroker
	ErrorCodeNone              = frame.ErrorCodeNone
	ErrorCodeInvalidArgument   = frame.ErrorCodeInvalidArgument
	ErrorCodeNotFound          = frame.ErrorCodeNotFound
	ErrorCodeUnavailable       = frame.ErrorCodeUnavailable
	ErrorCodeDeadlineExceeded  = frame.ErrorCodeDeadlineExceeded
	ErrorCodeResourceExhausted = frame.ErrorCodeResourceExhausted
	ErrorCodeInternal          = frame.ErrorCodeInternal
	ErrorCodeCanceled          = frame.ErrorCodeCanceled
	ErrorCodeUnsupported       = frame.ErrorCodeUnsupported
	ErrorCodeRateLimited       = frame.ErrorCodeRateLimited
	ErrorCodePermissionDenied  = frame.ErrorCodePermissionDenied
)

// CodeOf returns the messaging code for an error.
func CodeOf(err error) ErrorCode { return transport.ErrorCode(err) }

// RetryUnavailable retries a read or subscription after a connection loss.
func RetryUnavailable(ctx context.Context, attempt func(progress func()) error) error {
	return transport.RetryUnavailable(ctx, attempt)
}
