package main

import (
	"fmt"
	"os"
	"path/filepath"

	"amarconnect/internal/messaging"
	"amarconnect/internal/peers"
	"github.com/pelletier/go-toml/v2"
)

type peerAlias struct {
	Peer string `toml:"peer"`
	Name string `toml:"name"`
}

type config struct {
	LocalSocket    string               `toml:"local_socket"`
	ServiceAliases map[string]peerAlias `toml:"service_aliases"`
	TopicAliases   map[string]peerAlias `toml:"topic_aliases"`
	Network        *peers.Config        `toml:"network"`
	Codegen        map[string]any       `toml:"codegen"`
	Socket         string               `toml:"socket"`
	Services       map[string]string    `toml:"services"`
	PubSub         struct {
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
	if cfg.LocalSocket != "" && (!filepath.IsAbs(cfg.LocalSocket) || filepath.Clean(cfg.LocalSocket) == filepath.Clean(cfg.Socket)) {
		return cfg, fmt.Errorf("config %q: local_socket must be an absolute path distinct from socket", path)
	}
	for _, aliases := range []map[string]peerAlias{cfg.ServiceAliases, cfg.TopicAliases} {
		for name, alias := range aliases {
			if name == "" || alias.Peer == "" || cfg.Network == nil {
				return cfg, fmt.Errorf("config %q: alias %q requires a name and a configured peer", path, name)
			}
			peer, ok := cfg.Network.Peers[alias.Peer]
			if !ok || peer.Address == "" {
				return cfg, fmt.Errorf("config %q: alias %q requires an outbound address for peer %q", path, name, alias.Peer)
			}
		}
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
