package peers

import (
	"fmt"
	"strings"
)

type Config struct {
	QUICListen  string          `toml:"quic_listen"`
	Listen      string          `toml:"listen"`
	Certificate string          `toml:"certificate"`
	PrivateKey  string          `toml:"private_key"`
	CA          string          `toml:"ca"`
	Peers       map[string]Peer `toml:"peers"`
}

type Peer struct {
	QUICAddress    string   `toml:"quic_address"`
	MaxConnections int      `toml:"max_connections"`
	Address        string   `toml:"address"`
	Identity       string   `toml:"identity"`
	AllowCalls     []string `toml:"allow_calls"`
	AllowTopics    []string `toml:"allow_topics"`
}

func (config Config) validate() error {
	for name, peer := range config.Peers {
		for _, call := range peer.AllowCalls {
			service, operation, ok := strings.Cut(call, "/")
			if !ok || service == "" || operation == "" || strings.Contains(operation, "/") {
				return fmt.Errorf("peer %q: allow_calls entries must use service/operation", name)
			}
		}
	}
	return nil
}
