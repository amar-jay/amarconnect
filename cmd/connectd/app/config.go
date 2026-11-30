package app

import (
	"github.com/amar-jay/amarconnect/internal/messaging"
	"github.com/amar-jay/amarconnect/internal/projectconfig"
)

type config projectconfig.Config
type peerAlias = projectconfig.PeerAlias

func loadConfig(path string) (config, error) {
	cfg, err := projectconfig.Load(path)
	return config(cfg), err
}

func (cfg config) limits() messaging.Limits {
	return messaging.Limits{
		Ingress:    cfg.PubSub.PublishRate,
		Fanout:     cfg.PubSub.FanoutRate,
		Subscriber: cfg.PubSub.SubscriberRate,
		Burst:      cfg.PubSub.Burst,
	}
}
