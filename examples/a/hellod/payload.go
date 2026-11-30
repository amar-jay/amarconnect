package main

import (
	"fmt"

	transport "github.com/amar-jay/amarconnect"
	"github.com/amar-jay/amarconnect/examples/a/gen/demo"
	flatbuffers "github.com/google/flatbuffers/go"
)

func finish(b *flatbuffers.Builder, root flatbuffers.UOffsetT, kind string) transport.Message {
	b.FinishWithFileIdentifier(root, []byte(kind))
	return transport.Message{Payload: b.FinishedBytes(), PayloadType: kind}
}

func decode[T any](msg transport.Message, kind string, read func([]byte) (T, bool)) (value T, err error) {
	invalid := &transport.ReplyError{Code: transport.ErrorCodeInvalidArgument, Message: fmt.Sprintf("expected a valid %s payload", kind)}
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

func Stage(stage demo.Stage) transport.Message {
	b := flatbuffers.NewBuilder(32)
	value := &demo.DemoStageT{Stage: stage}
	return finish(b, value.Pack(b), demo.DemoStageIdentifier)
}

func DecodeStage(msg transport.Message) (demo.Stage, error) {
	return decode(msg, demo.DemoStageIdentifier, func(data []byte) (demo.Stage, bool) {
		stage := demo.GetRootAsDemoStage(data, 0).Stage()
		return stage, stage == demo.StageReady || stage == demo.StageWorking
	})
}
