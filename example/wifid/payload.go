package main

import (
	"fmt"

	"amarconnect/api/frame"
	"amarconnect/example/gen/demo"
	"amarconnect/internal/transport"
	flatbuffers "github.com/google/flatbuffers/go"
)

func finish(b *flatbuffers.Builder, root flatbuffers.UOffsetT, kind string) transport.Message {
	b.FinishWithFileIdentifier(root, []byte(kind))
	return transport.Message{Payload: b.FinishedBytes(), PayloadType: kind}
}

func decode[T any](msg transport.Message, kind string, read func([]byte) (T, bool)) (value T, err error) {
	invalid := &transport.ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: fmt.Sprintf("expected a valid %s payload", kind)}
	if msg.PayloadType != kind || transport.ValidatePayloadType(msg.Payload, kind) != nil {
		return value, invalid
	}
	defer func() {
		if recover() != nil {
			err = invalid
		}
	}()
	value, ok := read(msg.Payload)
	if !ok {
		return value, invalid
	}
	return value, nil
}

func WifiState(enabled bool) transport.Message {
	b := flatbuffers.NewBuilder(32)
	value := &demo.WifiStateT{Enabled: enabled}
	return finish(b, value.Pack(b), demo.WifiStateIdentifier)
}

func DecodeWifiState(msg transport.Message) (bool, error) {
	return decode(msg, demo.WifiStateIdentifier, func(data []byte) (bool, bool) {
		return demo.GetRootAsWifiState(data, 0).Enabled(), true
	})
}
