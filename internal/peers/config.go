package peers

import (
	"fmt"
	"strings"
)

type TailcatConfig struct {
	ServerKeyFile string `toml:"server_key_file"`
	ClientKeyFile string `toml:"client_key_file"`
	ListenPort    uint16 `toml:"listen_port"`
}

type Config struct {
	Tailcat     *TailcatConfig  `toml:"tailcat"`
	QUICListen  string          `toml:"quic_listen"`
	Listen      string          `toml:"listen"`
	Certificate string          `toml:"certificate"`
	PrivateKey  string          `toml:"private_key"`
	CA          string          `toml:"ca"`
	Peers       map[string]Peer `toml:"peers"`
}

type Peer struct {
	TailcatAddrFile string   `toml:"tailcat_addr_file"`
	TailcatPort     uint16   `toml:"tailcat_port"`
	TailcatNodeKey  string   `toml:"tailcat_node_key"`
	TailcatAddress  string   `toml:"tailcat_address"`
	QUICAddress     string   `toml:"quic_address"`
	MaxConnections  int      `toml:"max_connections"`
	Address         string   `toml:"address"`
	Identity        string   `toml:"identity"`
	AllowCalls      []string `toml:"allow_calls"`
	AllowTopics     []string `toml:"allow_topics"`
}

func (config Config) UsesTailcat() bool {
	if config.Tailcat != nil {
		return true
	}
	for _, peer := range config.Peers {
		if peer.TailcatAddrFile != "" || peer.TailcatPort != 0 || peer.TailcatNodeKey != "" {
			return true
		}
	}
	return false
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
