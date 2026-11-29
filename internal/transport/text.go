package transport

import (
	"amarconnect/api/frame"
	"amarconnect/api/text"
	flatbuffers "github.com/google/flatbuffers/go"
)

const TextType = "TEXT"

func Text(value string) Message {
	b := flatbuffers.NewBuilder(64)
	offset := b.CreateString(value)
	text.TextStart(b)
	text.TextAddValue(b, offset)
	b.FinishWithFileIdentifier(text.TextEnd(b), []byte(TextType))
	return Message{Payload: b.FinishedBytes(), PayloadType: TextType}
}

func DecodeText(msg Message) (value string, err error) {
	invalid := &ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "expected a valid TEXT payload"}
	if msg.PayloadType != TextType || ValidatePayloadType(msg.Payload, TextType) != nil {
		return "", invalid
	}
	defer func() {
		if recover() != nil {
			value, err = "", invalid
		}
	}()
	data := text.GetRootAsText(msg.Payload, 0).Value()
	if data == nil {
		return "", invalid
	}
	return string(data), nil
}
