// Package messaging implements local request routing and topic subscriptions.
package messaging

import (
	"bytes"
	"context"
	"maps"
	"sync"
	"time"

	"amarconnect/api/frame"
	"amarconnect/internal/transport"
)

// Broker routes local calls and distributes topic publications.
type Broker struct {
	services        map[string]string
	mu              sync.Mutex
	latest          map[string]*transport.Message
	subscriberCount int
	watchers        map[string]map[chan *transport.Message]struct{}
}

// New creates a broker with a fixed set of service routes.
func New(services map[string]string) *Broker {
	return &Broker{
		services: maps.Clone(services),
		latest:   make(map[string]*transport.Message),
		watchers: make(map[string]map[chan *transport.Message]struct{}),
	}
}

func (s *Broker) Handle(ctx context.Context, msg transport.Message, send func(transport.Message) error) error {
	switch msg.Kind {
	case frame.KindHello:
		name := string(msg.Payload)
		if name == "" {
			name = "world"
		}
		return send(transport.Message{Payload: []byte("Hello, " + name + "!")})
	case frame.KindCall:
		if msg.Service == "" || msg.Operation == "" {
			return &transport.ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "service and operation are required"}
		}
		socket := s.services[msg.Service]
		if socket == "" {
			return &transport.ReplyError{Code: frame.ErrorCodeNotFound, Message: "unknown service"}
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		msg.Kind = frame.KindHandle
		reply, err := transport.Exchange(ctx, socket, msg)
		if err != nil {
			return err
		}
		return send(reply)
	case frame.KindPublish:
		if err := s.publish(&msg); err != nil {
			return err
		}
		return send(transport.Message{})
	case frame.KindLatest:
		latest, err := s.latestValue(msg.Topic)
		if err != nil {
			return err
		}
		return send(*latest)
	case frame.KindSubscribe:
		return s.subscribe(ctx, msg.Topic, send)
	default:
		return &transport.ReplyError{Code: frame.ErrorCodeUnsupported, Message: "unsupported message kind"}
	}
}

func (s *Broker) publish(pub *transport.Message) error {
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
	// Retain only the topic and payload, independent of the incoming frame.
	pub = &transport.Message{Topic: pub.Topic, Payload: bytes.Clone(pub.Payload)}
	s.latest[pub.Topic] = pub
	for updates := range s.watchers[pub.Topic] {
		// Replace any queued value. A blocked stream never blocks publication.
		select {
		case <-updates:
		default:
		}
		updates <- pub
	}
	return nil
}

func (s *Broker) latestValue(name string) (*transport.Message, error) {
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

func (s *Broker) subscribe(ctx context.Context, name string, send func(transport.Message) error) error {
	if err := validateTopic(name); err != nil {
		return err
	}
	updates := make(chan *transport.Message, 1)
	s.mu.Lock()
	if s.subscriberCount >= 128 {
		s.mu.Unlock()
		return &transport.ReplyError{Code: frame.ErrorCodeResourceExhausted, Message: "subscriber limit reached"}
	}
	s.subscriberCount++
	if s.watchers[name] == nil {
		s.watchers[name] = make(map[chan *transport.Message]struct{})
	}
	s.watchers[name][updates] = struct{}{}
	snapshot := s.latest[name]
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.subscriberCount--
		delete(s.watchers[name], updates)
		if len(s.watchers[name]) == 0 {
			delete(s.watchers, name)
		}
		s.mu.Unlock()
	}()

	if snapshot != nil {
		if err := send(*snapshot); err != nil {
			return err
		}
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case pub := <-updates:
			if err := send(*pub); err != nil {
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
