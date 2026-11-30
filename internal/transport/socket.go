// Package transport handles bounded FlatBuffers frames over Unix sockets.
package transport

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"time"

	"github.com/amar-jay/amarconnect/api/frame"
	flatbuffers "github.com/google/flatbuffers/go"
)

const (
	maxFrame         = 4 << 20
	frameTimeout     = 5 * time.Second
	exchangeTimeout  = 6 * time.Second
	acceptRetryDelay = 250 * time.Millisecond
)

// PeerHandler receives requests tagged with the authenticated peer name.
type PeerHandler func(context.Context, string, Message, func(Message) error) error

type Message struct {
	Kind                      frame.Kind
	Peer                      string
	budgetMillis              uint32
	reusableConnection        bool
	Service, Operation, Topic string
	Payload                   []byte
	PayloadType               string
	Error                     string
	ErrorCode                 frame.ErrorCode
	callOutcome               frame.CallOutcome
	deadlineUnixNanos         int64
	ReceivedBytes             int
	StatePublishedUnixNanos   int64
}

func validateKind(kind frame.Kind) error {
	switch kind {
	case frame.KindCall, frame.KindPublish, frame.KindSubscribe,
		frame.KindLatest, frame.KindHandle, frame.KindReply, frame.KindWatchBroker:
		return nil
	default:
		return &ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "message kind must be recognized and nonzero"}
	}
}

// ValidatePayloadType checks the declared FlatBuffers file identifier.
func ValidatePayloadType(payload []byte, declared string) error {
	if len(payload) == 0 && declared == "" {
		return nil
	}
	if declared == "TEXT" {
		return &ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "generic text payloads are unsupported"}
	}
	if len(declared) != 4 || len(payload) < 8 || string(payload[4:8]) != declared {
		return &ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "payload requires a matching four-byte FlatBuffers type"}
	}
	for _, c := range []byte(declared) {
		if c < 0x21 || c > 0x7e {
			return &ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "payload type must contain printable ASCII"}
		}
	}
	return nil
}

func Read(r io.Reader) (Message, error) {
	return readFrame(context.Background(), r)
}

func readFrame(ctx context.Context, r io.Reader) (message Message, err error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return Message{}, err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size < 8 || size > maxFrame {
		return Message{}, errors.New("invalid frame size")
	}
	if err := reserveFrame(ctx, int64(size)); err != nil {
		return Message{}, err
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
	kind := f.Kind()
	if err := validateKind(kind); err != nil {
		return Message{}, err
	}
	payload, payloadType := f.PayloadBytes(), string(f.PayloadType())
	if err := ValidatePayloadType(payload, payloadType); err != nil {
		return Message{}, err
	}
	return Message{Kind: kind, Peer: string(f.Peer()), budgetMillis: f.BudgetMillis(), reusableConnection: f.ReusableConnection(), Service: string(f.Service()), Operation: string(f.Operation()),
		Topic: string(f.Topic()), Payload: payload, PayloadType: payloadType, Error: string(f.Error()), ErrorCode: f.ErrorCode(), deadlineUnixNanos: f.DeadlineUnixNanos(), ReceivedBytes: int(size) + len(header),
		StatePublishedUnixNanos: f.StatePublishedUnixNanos(), callOutcome: f.CallOutcome()}, nil
}

func encode(m Message) ([]byte, error) {
	if err := validateKind(m.Kind); err != nil {
		return nil, err
	}
	if err := ValidatePayloadType(m.Payload, m.PayloadType); err != nil {
		return nil, err
	}
	if len(m.Payload)+len(m.Service)+len(m.Operation)+len(m.Topic)+len(m.Error)+len(m.Peer) > maxFrame-128 {
		return nil, errors.New("message too large")
	}
	b := flatbuffers.NewBuilder(256)
	service, operation := b.CreateString(m.Service), b.CreateString(m.Operation)
	topic, failure := b.CreateString(m.Topic), b.CreateString(m.Error)
	payload := b.CreateByteVector(m.Payload)
	payloadType := b.CreateString(m.PayloadType)
	peer := b.CreateString(m.Peer)
	frame.MessageStart(b)
	frame.MessageAddKind(b, m.Kind)
	frame.MessageAddStatePublishedUnixNanos(b, m.StatePublishedUnixNanos)
	frame.MessageAddPeer(b, peer)
	frame.MessageAddBudgetMillis(b, m.budgetMillis)
	frame.MessageAddReusableConnection(b, m.reusableConnection)
	frame.MessageAddDeadlineUnixNanos(b, m.deadlineUnixNanos)
	frame.MessageAddService(b, service)
	frame.MessageAddOperation(b, operation)
	frame.MessageAddTopic(b, topic)
	frame.MessageAddPayload(b, payload)
	frame.MessageAddPayloadType(b, payloadType)
	frame.MessageAddError(b, failure)
	frame.MessageAddErrorCode(b, m.ErrorCode)
	frame.MessageAddCallOutcome(b, m.callOutcome)
	b.FinishWithFileIdentifier(frame.MessageEnd(b), []byte("AMRC"))
	return b.FinishedBytes(), nil
}

// ReplySize measures the bytes written for a reply including its frame header.
func ReplySize(m Message) (int, error) {
	m.Kind = frame.KindReply
	m.deadlineUnixNanos = 0
	data, err := encode(m)
	return len(data) + 4, err
}

func Write(w io.Writer, m Message) error {
	data, err := encode(m)
	if err != nil {
		return err
	}
	return writeFrame(w, data)
}

func writeFrame(w io.Writer, data []byte) error {
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(data)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}

func Open(ctx context.Context, socket string, m Message) (net.Conn, func(), error) {
	conn, closeConn, _, err := open(ctx, socket, m)
	return conn, closeConn, err
}

func open(ctx context.Context, socket string, m Message) (net.Conn, func(), bool, error) {
	conn, err := Dial(ctx, func() (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	})
	if err != nil {
		return nil, nil, false, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	closeConn := func() { stop(); conn.Close() }
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetReadDeadline(deadline)
		m.deadlineUnixNanos = deadline.UnixNano()
	}
	writeCtx, cancel := context.WithTimeout(ctx, frameTimeout)
	defer cancel()
	deadline, _ := writeCtx.Deadline()
	conn.SetWriteDeadline(deadline)
	data, err := encode(m)
	if err != nil {
		closeConn()
		return nil, nil, false, contextError(ctx, err)
	}
	if err := writeFrame(conn, data); err != nil {
		closeConn()
		return nil, nil, true, contextError(ctx, err)
	}
	return conn, closeConn, true, nil
}

func Exchange(ctx context.Context, socket string, m Message) (Message, error) {
	reply, _, err := exchange(ctx, socket, m)
	return reply, err
}

// ExchangeCall sends one request and reports the known delivery stage on error.
func ExchangeCall(ctx context.Context, socket string, m Message) (Message, error) {
	if m.Kind != frame.KindCall && m.Kind != frame.KindHandle {
		return Message{}, &CallError{Outcome: frame.CallOutcomeNotDispatched, Err: &ReplyError{
			Code: frame.ErrorCodeInvalidArgument, Message: "expected a call request",
		}}
	}
	reply, outcome, err := exchange(ctx, socket, m)
	if err != nil {
		return reply, &CallError{Outcome: outcome, Err: err}
	}
	return reply, nil
}

func exchange(ctx context.Context, socket string, m Message) (Message, frame.CallOutcome, error) {
	ctx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	conn, closeConn, attemptedWrite, err := open(ctx, socket, m)
	if err != nil {
		outcome := frame.CallOutcomeNotDispatched
		if attemptedWrite {
			outcome = frame.CallOutcomeUnknown
		}
		return Message{}, outcome, err
	}
	defer closeConn()
	reply, err := readReply(ctx, conn)
	err = contextError(ctx, err)
	if err == nil || (m.Kind == frame.KindHandle && reply.Kind == frame.KindReply) {
		return reply, frame.CallOutcomeReplied, err
	}
	if reply.Kind == frame.KindReply {
		switch reply.callOutcome {
		case frame.CallOutcomeNotDispatched, frame.CallOutcomeReplied:
			return reply, reply.callOutcome, err
		}
	}
	return reply, frame.CallOutcomeUnknown, err
}

func contextError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// The socket deadline can fire before the context timer is scheduled.
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	return err
}

func Reply(r io.Reader) (Message, error) {
	msg, err := readReply(context.Background(), r)
	if err != nil {
		return Message{}, err
	}
	return msg, nil
}

func readReply(ctx context.Context, r io.Reader) (Message, error) {
	m, err := readFrame(ctx, r)
	if err != nil {
		return Message{}, err
	}
	if m.Kind != frame.KindReply {
		return Message{}, errors.New("expected reply frame")
	}
	if m.ErrorCode != frame.ErrorCodeNone || m.Error != "" {
		code := m.ErrorCode
		if code == frame.ErrorCodeNone {
			code = frame.ErrorCodeInternal
		}
		return m, &ReplyError{Code: code, Message: m.Error}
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
		conn, err := Accept(ctx, listener)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go serveConn(ctx, conn, handle)
	}
}

// ServePeerConn handles sequential requests on an authenticated connection.
func ServePeerConn(ctx context.Context, conn net.Conn, idle time.Duration, handle func(context.Context, Message, func(Message) error) error) {
	servePeer(ctx, conn, idle, true, handle)
}

// ServePeerStream serves one peer request on a bidirectional stream.
func ServePeerStream(ctx context.Context, conn net.Conn, idle time.Duration, handle func(context.Context, Message, func(Message) error) error) {
	servePeer(ctx, conn, idle, false, handle)
}

func servePeer(ctx context.Context, conn net.Conn, idle time.Duration, reusable bool, handle func(context.Context, Message, func(Message) error) error) {
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	reader := bufio.NewReader(conn)
	for ctx.Err() == nil {
		if conn.SetReadDeadline(time.Now().Add(idle)) != nil {
			return
		}
		if _, err := reader.Peek(1); err != nil {
			return
		}
		if conn.SetReadDeadline(time.Now().Add(frameTimeout)) != nil {
			return
		}
		frameCtx, releaseFrames := beginFrameScope(ctx)
		msg, err := readFrame(frameCtx, reader)
		if err != nil || msg.budgetMillis == 0 {
			releaseFrames()
			return
		}
		requestCtx, cancel := context.WithTimeout(frameCtx, min(frameTimeout, time.Duration(msg.budgetMillis)*time.Millisecond))
		sent := false
		var writeErr error
		send := func(reply Message) error {
			if sent {
				return errors.New("peer requests receive exactly one reply")
			}
			sent = true
			reply.Kind, reply.Peer = frame.KindReply, ""
			reply.deadlineUnixNanos, reply.budgetMillis = 0, 0
			reply.reusableConnection = reusable
			deadline, _ := requestCtx.Deadline()
			writeErr = conn.SetWriteDeadline(deadline)
			if writeErr == nil {
				writeErr = Write(conn, reply)
			}
			return writeErr
		}
		err = handle(requestCtx, msg, send)
		if !sent && err != nil {
			err = send(Message{Error: err.Error(), ErrorCode: ErrorCode(err)})
		}
		expired := requestCtx.Err() != nil
		cancel()
		releaseFrames()
		if !reusable || !sent || writeErr != nil || err != nil || expired {
			return
		}
	}
}

func serveConn(ctx context.Context, conn net.Conn, handle func(context.Context, Message, func(Message) error) error) {

	defer conn.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	readDeadline := time.Now().Add(frameTimeout)
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(readDeadline) {
		readDeadline = deadline
	}
	conn.SetReadDeadline(readDeadline)
	frameCtx, releaseFrames := beginFrameScope(ctx)
	defer releaseFrames()
	msg, err := readFrame(frameCtx, conn)
	if err != nil {
		return
	}
	conn.SetReadDeadline(time.Time{})
	go func() {
		var extra [1]byte
		conn.Read(extra[:])
		cancel()
	}()
	requestCtx := frameCtx
	stream := msg.Kind == frame.KindSubscribe || msg.Kind == frame.KindWatchBroker
	if stream && len(msg.Payload) == 0 {
		// Empty FlatBuffers vectors can still reference the receive buffer.
		msg.Payload = nil
		releaseFrames()
		requestCtx = ctx
	}
	if !stream && msg.deadlineUnixNanos != 0 {
		var cancelRequest context.CancelFunc
		requestCtx, cancelRequest = context.WithDeadline(requestCtx, time.Unix(0, msg.deadlineUnixNanos))
		defer cancelRequest()
	}
	writeFailed := false
	send := func(reply Message) error {
		if err := requestCtx.Err(); err != nil {
			return err
		}
		reply.deadlineUnixNanos = 0
		reply.budgetMillis = 0
		reply.reusableConnection = false
		reply.Peer = ""
		reply.Kind = frame.KindReply
		deadline := time.Now().Add(frameTimeout)
		if until, ok := requestCtx.Deadline(); ok && until.Before(deadline) {
			deadline = until
		}
		conn.SetWriteDeadline(deadline)
		err := Write(conn, reply)
		writeFailed = err != nil
		return err
	}
	if requestCtx.Err() != nil {
		return
	}
	if err := handle(requestCtx, msg, send); err != nil && !writeFailed {
		_ = send(Message{Error: err.Error(), ErrorCode: ErrorCode(err), callOutcome: CallOutcomeOf(err)})
	}
}

// ExchangePeer sends one request on an authenticated connection.
func ExchangePeer(ctx context.Context, conn net.Conn, msg Message) (Message, bool, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return Message{}, false, errors.New("peer exchange requires a deadline")
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return Message{}, false, context.DeadlineExceeded
	}
	msg.deadlineUnixNanos = 0
	msg.budgetMillis = uint32(max(1, min(remaining, frameTimeout).Milliseconds()))
	if err := conn.SetDeadline(deadline); err != nil {
		return Message{}, false, err
	}
	if err := Write(conn, msg); err != nil {
		return Message{}, false, contextError(ctx, err)
	}
	reply, err := readReply(ctx, conn)
	return reply, reply.reusableConnection, contextError(ctx, err)
}
