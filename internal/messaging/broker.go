// Package messaging implements local request routing and topic subscriptions.
package messaging

import (
	"context"
	"maps"
	"sync"
	"time"

	connectv1 "amarconnect/api/connect/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Broker routes local calls and distributes topic publications.
type Broker struct {
	connectv1.UnimplementedConnectServiceServer
	services map[string]connectv1.LocalServiceClient
	mu       sync.Mutex
	latest   map[string]*connectv1.Publication
	watchers map[string]map[chan *connectv1.Publication]struct{}
}

// New creates a broker with a fixed set of service routes.
func New(services map[string]connectv1.LocalServiceClient) *Broker {
	return &Broker{
		services: maps.Clone(services),
		latest:   make(map[string]*connectv1.Publication),
		watchers: make(map[string]map[chan *connectv1.Publication]struct{}),
	}
}

func (s *Broker) Call(ctx context.Context, req *connectv1.CallRequest) (*connectv1.ServiceReply, error) {
	if req.GetService() == "" || req.GetRequest().GetOperation() == "" {
		return nil, status.Error(codes.InvalidArgument, "service and operation are required")
	}
	service := s.services[req.GetService()]
	if service == nil {
		return nil, status.Error(codes.NotFound, "unknown service")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return service.Handle(ctx, req.GetRequest())
}

func (s *Broker) Publish(_ context.Context, pub *connectv1.Publication) (*connectv1.PublishReply, error) {
	if err := validateTopic(pub.GetTopic()); err != nil {
		return nil, err
	}
	if len(pub.GetPayload()) > 64*1024 {
		return nil, status.Error(codes.InvalidArgument, "publication exceeds 64 KiB")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.latest[pub.Topic] == nil && len(s.latest) >= 128 {
		return nil, status.Error(codes.ResourceExhausted, "topic limit reached")
	}
	s.latest[pub.Topic] = pub
	for updates := range s.watchers[pub.Topic] {
		// Replace any queued value. A blocked stream never blocks publication.
		select {
		case <-updates:
		default:
		}
		updates <- pub
	}
	return &connectv1.PublishReply{}, nil
}

func (s *Broker) GetLatest(_ context.Context, topic *connectv1.Topic) (*connectv1.Publication, error) {
	if err := validateTopic(topic.GetName()); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pub := s.latest[topic.Name]
	if pub == nil {
		return nil, status.Error(codes.NotFound, "topic has no value")
	}
	return pub, nil
}

func (s *Broker) Subscribe(topic *connectv1.Topic, stream grpc.ServerStreamingServer[connectv1.Publication]) error {
	name := topic.GetName()
	if err := validateTopic(name); err != nil {
		return err
	}
	updates := make(chan *connectv1.Publication, 1)
	s.mu.Lock()
	if s.watchers[name] == nil {
		s.watchers[name] = make(map[chan *connectv1.Publication]struct{})
	}
	s.watchers[name][updates] = struct{}{}
	snapshot := s.latest[name]
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.watchers[name], updates)
		if len(s.watchers[name]) == 0 {
			delete(s.watchers, name)
		}
		s.mu.Unlock()
	}()

	if snapshot != nil {
		if err := stream.Send(snapshot); err != nil {
			return err
		}
	}
	for {
		select {
		case <-stream.Context().Done():
			return stream.Context().Err()
		case pub := <-updates:
			if err := stream.Send(pub); err != nil {
				return err
			}
		}
	}
}

func validateTopic(name string) error {
	if name == "" || len(name) > 128 {
		return status.Error(codes.InvalidArgument, "topic name must be 1–128 bytes")
	}
	return nil
}
