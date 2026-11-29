package main

import (
	"fmt"
	"os"
	"path/filepath"

	"amarconnect/internal/messaging"
	"amarconnect/internal/peers"
	"github.com/pelletier/go-toml/v2"
)

type config struct {
	Network  *peers.Config     `toml:"network"`
	Codegen  map[string]any    `toml:"codegen"`
	Socket   string            `toml:"socket"`
	Services map[string]string `toml:"services"`
	PubSub   struct {
		PublishRate    int `toml:"publish_rate"`
		FanoutRate     int `toml:"fanout_rate"`
		SubscriberRate int `toml:"subscriber_rate"`
		Burst          int `toml:"burst"`
	} `toml:"pubsub"`
}

func loadConfig(path string) (config, error) {
	var cfg config
	cfg.Socket = "/tmp/connectd.sock"
	cfg.PubSub.PublishRate = 4 << 20
	cfg.PubSub.FanoutRate = 4 << 20
	cfg.PubSub.SubscriberRate = 1 << 20
	cfg.PubSub.Burst = 128 << 10
	if path == "" {
		return cfg, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return cfg, fmt.Errorf("open config: %w", err)
	}
	defer f.Close()
	if err := toml.NewDecoder(f).DisallowUnknownFields().Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("decode config %q: %w", path, err)
	}
	if cfg.Socket == "" {
		return cfg, fmt.Errorf("config %q: socket must not be empty", path)
	}
	for name, socket := range cfg.Services {
		if name == "" || !filepath.IsAbs(socket) {
			return cfg, fmt.Errorf("config %q: service %q must have a nonempty name and an absolute socket path", path, name)
		}
	}
	if cfg.PubSub.PublishRate <= 0 || cfg.PubSub.FanoutRate <= 0 || cfg.PubSub.SubscriberRate <= 0 || cfg.PubSub.Burst < 66*1024 {
		return cfg, fmt.Errorf("config %q: pubsub rates must be positive and burst must be at least 67584 bytes", path)
	}
	return cfg, nil
}

func (cfg config) limits() messaging.Limits {
	return messaging.Limits{
		Ingress:    cfg.PubSub.PublishRate,
		Fanout:     cfg.PubSub.FanoutRate,
		Subscriber: cfg.PubSub.SubscriberRate,
		Burst:      cfg.PubSub.Burst,
	}
}
