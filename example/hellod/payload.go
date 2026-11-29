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

func GreetingRequest(name string) transport.Message {
	b := flatbuffers.NewBuilder(64)
	value := b.CreateString(name)
	demo.GreetingRequestStart(b)
	demo.GreetingRequestAddName(b, value)
	return finish(b, demo.GreetingRequestEnd(b), "GREQ")
}

func DecodeGreetingRequest(msg transport.Message) (string, error) {
	return decode(msg, "GREQ", func(data []byte) (string, bool) {
		name := demo.GetRootAsGreetingRequest(data, 0).Name()
		return string(name), name != nil
	})
}

func GreetingReply(greeting string) transport.Message {
	b := flatbuffers.NewBuilder(64)
	value := b.CreateString(greeting)
	demo.GreetingReplyStart(b)
	demo.GreetingReplyAddGreeting(b, value)
	return finish(b, demo.GreetingReplyEnd(b), "GREP")
}

func DecodeGreetingReply(msg transport.Message) (string, error) {
	return decode(msg, "GREP", func(data []byte) (string, bool) {
		greeting := demo.GetRootAsGreetingReply(data, 0).Greeting()
		return string(greeting), greeting != nil
	})
}

func DecodeWifiState(msg transport.Message) (bool, error) {
	return decode(msg, "WIFI", func(data []byte) (bool, bool) {
		return demo.GetRootAsWifiState(data, 0).Enabled(), true
	})
}

func Stage(stage demo.Stage) transport.Message {
	b := flatbuffers.NewBuilder(32)
	demo.DemoStageStart(b)
	demo.DemoStageAddStage(b, stage)
	return finish(b, demo.DemoStageEnd(b), "STAG")
}

func DecodeStage(msg transport.Message) (demo.Stage, error) {
	return decode(msg, "STAG", func(data []byte) (demo.Stage, bool) {
		stage := demo.GetRootAsDemoStage(data, 0).Stage()
		return stage, stage == demo.StageReady || stage == demo.StageWorking
	})
}
