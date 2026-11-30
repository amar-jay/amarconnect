package peers

import (
	"github.com/amar-jay/amarconnect/api/frame"
	"github.com/amar-jay/amarconnect/internal/transport"
	"slices"
	"strings"
)

func failure(code frame.ErrorCode, message string) *transport.ReplyError {
	return &transport.ReplyError{Code: code, Message: message}
}

func validateRead(msg transport.Message) error {
	if msg.Kind != frame.KindCall && msg.Kind != frame.KindLatest {
		return failure(frame.ErrorCodeUnsupported, "peer routes support only calls and latest reads")
	}
	if len(msg.Payload) != 0 || msg.PayloadType != "" || msg.Error != "" || msg.ErrorCode != frame.ErrorCodeNone {
		return failure(frame.ErrorCodeInvalidArgument, "peer reads must not carry a payload or reply fields")
	}
	switch msg.Kind {
	case frame.KindCall:
		if msg.Service == "" || msg.Operation == "" || msg.Topic != "" ||
			strings.Contains(msg.Service, "/") || strings.Contains(msg.Operation, "/") {
			return failure(frame.ErrorCodeInvalidArgument, "peer call requires a service and operation")
		}
	case frame.KindLatest:
		if msg.Topic == "" || len(msg.Topic) > 128 || msg.Service != "" || msg.Operation != "" {
			return failure(frame.ErrorCodeInvalidArgument, "peer latest read requires a topic")
		}
	}
	return nil
}

// Peer replies preserve failure codes without exposing provider diagnostics.
func publicReadError(err error) error {
	code := transport.ErrorCode(err)
	var message string
	switch code {
	case frame.ErrorCodeInvalidArgument:
		message = "invalid remote read"
	case frame.ErrorCodeNotFound:
		message = "remote service or value not found"
	case frame.ErrorCodeUnavailable:
		message = "remote service unavailable"
	case frame.ErrorCodeDeadlineExceeded:
		message = "remote read deadline exceeded"
	case frame.ErrorCodeCanceled:
		message = "remote read canceled"
	case frame.ErrorCodePermissionDenied:
		message = "remote read not authorized"
	case frame.ErrorCodeUnsupported:
		message = "remote operation unsupported"
	case frame.ErrorCodeResourceExhausted, frame.ErrorCodeRateLimited:
		message = "remote read capacity exceeded"
	default:
		code, message = frame.ErrorCodeInternal, "remote read failed"
	}
	return failure(code, message)
}

func (p Peer) allows(msg transport.Message) bool {
	if msg.Peer != "" || validateRead(msg) != nil {
		return false
	}
	switch msg.Kind {
	case frame.KindCall:
		return slices.Contains(p.AllowCalls, msg.Service+"/"+msg.Operation)
	case frame.KindLatest:
		return slices.Contains(p.AllowTopics, msg.Topic)
	}
	return false
}
