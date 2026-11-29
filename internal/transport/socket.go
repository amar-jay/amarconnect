// Package transport handles bounded FlatBuffers frames over Unix sockets.
package transport

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"time"

	"amarconnect/api/frame"
	flatbuffers "github.com/google/flatbuffers/go"
)

const maxFrame = 4 << 20

type Message struct {
	Kind                      frame.Kind
	Service, Operation, Topic string
	Payload                   []byte
	Error                     string
}

func Read(r io.Reader) (message Message, err error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return Message{}, err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size < 8 || size > maxFrame {
		return Message{}, errors.New("invalid frame size")
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return Message{}, err
	}
	if string(data[4:8]) != "AMRC" {
		return Message{}, errors.New("invalid frame identifier")
	}
	// The Go FlatBuffers accessors panic on some malformed offsets.
	defer func() {
		if recover() != nil {
			message, err = Message{}, errors.New("invalid FlatBuffers message")
		}
	}()
	f := frame.GetRootAsMessage(data, 0)
	return Message{Kind: f.Kind(), Service: string(f.Service()), Operation: string(f.Operation()),
		Topic: string(f.Topic()), Payload: f.PayloadBytes(), Error: string(f.Error())}, nil
}

func Write(w io.Writer, m Message) error {
	if len(m.Payload)+len(m.Service)+len(m.Operation)+len(m.Topic)+len(m.Error) > maxFrame-128 {
		return errors.New("message too large")
	}
	b := flatbuffers.NewBuilder(256)
	service, operation := b.CreateString(m.Service), b.CreateString(m.Operation)
	topic, failure := b.CreateString(m.Topic), b.CreateString(m.Error)
	payload := b.CreateByteVector(m.Payload)
	frame.MessageStart(b)
	frame.MessageAddKind(b, m.Kind)
	frame.MessageAddService(b, service)
	frame.MessageAddOperation(b, operation)
	frame.MessageAddTopic(b, topic)
	frame.MessageAddPayload(b, payload)
	frame.MessageAddError(b, failure)
	b.FinishWithFileIdentifier(frame.MessageEnd(b), []byte("AMRC"))
	data := b.FinishedBytes()
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(data)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}

func Open(ctx context.Context, socket string, m Message) (net.Conn, func(), error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	closeConn := func() { stop(); conn.Close() }
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	if err := Write(conn, m); err != nil {
		closeConn()
		return nil, nil, err
	}
	return conn, closeConn, nil
}

func Exchange(ctx context.Context, socket string, m Message) (Message, error) {
	conn, closeConn, err := Open(ctx, socket, m)
	if err != nil {
		return Message{}, err
	}
	defer closeConn()
	return Reply(conn)
}

func Reply(r io.Reader) (Message, error) {
	m, err := Read(r)
	if err != nil {
		return Message{}, err
	}
	if m.Kind != frame.KindReply {
		return Message{}, errors.New("expected reply frame")
	}
	if m.Error != "" {
		return Message{}, errors.New(m.Error)
	}
	return m, nil
}

// Serve handles one request or subscription per connection and closes active
// connections during shutdown. The read monitor cancels work when a peer leaves.
func Serve(ctx context.Context, listener net.Listener, handle func(context.Context, Message, func(Message) error) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go func() {
			defer conn.Close()
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			stop := context.AfterFunc(ctx, func() { conn.Close() })
			defer stop()
			conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			msg, err := Read(conn)
			if err != nil {
				return
			}
			conn.SetReadDeadline(time.Time{})
			go func() {
				var extra [1]byte
				conn.Read(extra[:])
				cancel()
			}()
			send := func(reply Message) error {
				reply.Kind = frame.KindReply
				conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				return Write(conn, reply)
			}
			if err := handle(ctx, msg, send); err != nil && ctx.Err() == nil {
				_ = send(Message{Error: err.Error()})
			}
		}()
	}
}
