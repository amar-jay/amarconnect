// Package messaging implements local request routing and topic subscriptions.
package messaging

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"net"
	"sync"
	"time"

	"github.com/amar-jay/amarconnect/api/frame"
	"github.com/amar-jay/amarconnect/internal/transport"
)

// Broker routes local calls and distributes topic publications.
type Broker struct {
	limits          Limits
	ingress, fanout bucket
	services        map[string]string
	mu              sync.Mutex
	latest          map[string]*publication
	streams         chan struct{}
	watchers        map[string]map[chan *publication]struct{}
}

type publication struct {
	message transport.Message
	size    int
}

// New creates a broker with a fixed set of service routes.
func New(services map[string]string, limits Limits) *Broker {
	return &Broker{
		limits:   limits,
		ingress:  newBucket(limits.Ingress, limits.Burst),
		fanout:   newBucket(limits.Fanout, limits.Burst),
		services: maps.Clone(services),
		streams:  make(chan struct{}, 128),
		latest:   make(map[string]*publication),
		watchers: make(map[string]map[chan *publication]struct{}),
	}
}

func (s *Broker) Handle(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
	switch msg.Kind {
	case frame.KindCall:
		if msg.Service == "" || msg.Operation == "" {
			return undispatched(frame.ErrorCodeInvalidArgument, "service and operation are required")
		}
		socket := s.services[msg.Service]
		if socket == "" {
			return undispatched(frame.ErrorCodeNotFound, "unknown service")
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		msg.Kind = frame.KindHandle
		reply, err := transport.ExchangeCall(ctx, socket, msg)
		if err != nil {
			var socketError *net.OpError
			if errors.As(err, &socketError) && socketError.Op == "dial" && transport.ErrorCode(err) == frame.ErrorCodeUnavailable {
				return undispatched(frame.ErrorCodeUnavailable, "configured service is offline")
			}
			return err
		}
		return send(reply)
	case frame.KindSubscribe, frame.KindWatchBroker:
		return s.stream(ctx, msg, send)
	case frame.KindPublish:
		if err := s.publish(msg); err != nil {
			return err
		}
		return send(transport.Message{})
	case frame.KindLatest:
		latest, err := s.latestValue(msg.Topic)
		if err != nil {
			return err
		}
		return send(latest.message)
	default:
		return &transport.ReplyError{Code: frame.ErrorCodeUnsupported, Message: "unsupported message kind"}
	}
}

func undispatched(code frame.ErrorCode, message string) error {
	return &transport.CallError{
		Outcome: frame.CallOutcomeNotDispatched,
		Err:     &transport.ReplyError{Code: code, Message: message},
	}
}

func (s *Broker) publish(pub transport.Message) error {
	if err := validateTopic(pub.Topic); err != nil {
		return err
	}
	if len(pub.Payload) > 64*1024 {
		return &transport.ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "publication exceeds 64 KiB"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.latest[pub.Topic] == nil && len(s.latest) >= 128 {
		return &transport.ReplyError{Code: frame.ErrorCodeResourceExhausted, Message: "topic limit reached"}
	}
	if pub.ReceivedBytes > s.limits.Burst || s.ingress.delay(time.Now(), pub.ReceivedBytes) > 0 {
		return &transport.ReplyError{Code: frame.ErrorCodeRateLimited, Message: "publication bandwidth exceeded"}
	}
	s.ingress.tokens -= float64(pub.ReceivedBytes)
	if previous := s.latest[pub.Topic]; previous != nil && previous.message.StatePublishedUnixNanos != 0 &&
		(pub.StatePublishedUnixNanos <= 0 || pub.PayloadType != previous.message.PayloadType) {
		return &transport.ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "state topic requires a snapshot of its existing payload type"}
	}
	retained := transport.Message{Topic: pub.Topic, Payload: bytes.Clone(pub.Payload), PayloadType: pub.PayloadType}
	if pub.StatePublishedUnixNanos != 0 {
		if pub.StatePublishedUnixNanos < 0 || len(pub.Payload) == 0 {
			return &transport.ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "invalid state publication"}
		}
		retained.StatePublishedUnixNanos = time.Now().UnixNano()
	}
	size, err := transport.ReplySize(retained)
	if err != nil {
		return err
	}
	item := &publication{message: retained, size: size}
	s.latest[pub.Topic] = item
	for updates := range s.watchers[pub.Topic] {
		// Replace any queued value. A blocked stream never blocks publication.
		select {
		case <-updates:
		default:
		}
		updates <- item
	}
	return nil
}

func (s *Broker) latestValue(name string) (*publication, error) {
	if err := validateTopic(name); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pub := s.latest[name]
	if pub == nil {
		return nil, &transport.ReplyError{Code: frame.ErrorCodeNotFound, Message: "topic has no value"}
	}
	return pub, nil
}

func (s *Broker) stream(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
	if msg.Service != "" || msg.Operation != "" || len(msg.Payload) != 0 || msg.PayloadType != "" ||
		msg.Error != "" || msg.ErrorCode != frame.ErrorCodeNone || msg.Peer != "" ||
		msg.StatePublishedUnixNanos != 0 {
		return &transport.ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "unexpected stream request fields"}
	}
	if msg.Kind == frame.KindWatchBroker {
		if msg.Topic != "" {
			return &transport.ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "broker watch takes no arguments"}
		}
	} else if err := validateTopic(msg.Topic); err != nil {
		return err
	}

	select {
	case s.streams <- struct{}{}:
		defer func() { <-s.streams }()
	default:
		return &transport.ReplyError{Code: frame.ErrorCodeResourceExhausted, Message: "persistent stream limit reached"}
	}
	if msg.Kind == frame.KindWatchBroker {
		return s.watchBroker(ctx, send)
	}
	return s.subscribe(ctx, msg.Topic, send)
}

func (s *Broker) subscribe(ctx context.Context, name string, send func(transport.Message) error) error {
	updates := make(chan *publication, 1)
	s.mu.Lock()
	if s.watchers[name] == nil {
		s.watchers[name] = make(map[chan *publication]struct{})
	}
	s.watchers[name][updates] = struct{}{}
	if snapshot := s.latest[name]; snapshot != nil {
		updates <- snapshot
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.watchers[name], updates)
		if len(s.watchers[name]) == 0 {
			delete(s.watchers, name)
		}
		s.mu.Unlock()
	}()

	budget := newBucket(s.limits.Subscriber, s.limits.Burst)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case pub := <-updates:
			s.mu.Lock()
			// Prefer a newer publication if one arrived before we acquired the lock.
			select {
			case pub = <-updates:
			default:
			}
			now := time.Now()
			delay := max(budget.delay(now, pub.size), s.fanout.delay(now, pub.size))
			if delay > 0 {
				updates <- pub // Publishers can replace it while we wait.
				s.mu.Unlock()
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
				continue
			}
			budget.tokens -= float64(pub.size)
			s.fanout.tokens -= float64(pub.size)
			s.mu.Unlock()
			if err := send(pub.message); err != nil {
				return err
			}
		}
	}
}

func validateTopic(name string) error {
	if name == "" || len(name) > 128 {
		return &transport.ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "topic name must be 1–128 bytes"}
	}
	return nil
}
