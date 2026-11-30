package peers

import (
	"fmt"
	"strings"
)

type TailcatConfig struct {
	ServerKeyFile         string `toml:"server_key_file"`
	ClientKeyFile         string `toml:"client_key_file"`
	DERPMapURL            string `toml:"derp_map_url"`
	DERPMapRefreshSeconds uint32 `toml:"derp_map_refresh_seconds"`
	DERPRegionID          int64  `toml:"derp_region_id"`
	ListenPort            uint16 `toml:"listen_port"`
}

type Config struct {
	ReadCalls   []string        `toml:"read_calls"`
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
	reads := make(map[string]bool, len(config.ReadCalls))
	for _, operation := range config.ReadCalls {
		if !validReadOperation(operation) {
			return fmt.Errorf("read_calls entries must use service/operation")
		}
		reads[operation] = true
	}
	for name, peer := range config.Peers {
		for _, call := range peer.AllowCalls {
			if !validReadOperation(call) {
				return fmt.Errorf("peer %q: allow_calls entries must use service/operation", name)
			}
			if !reads[call] {
				return fmt.Errorf("peer %q: %q must be declared in network.read_calls before it can be granted", name, call)
			}
		}
	}
	return nil
}

func (config Config) Validate() error {
	return config.validate()
}

func validReadOperation(value string) bool {
	service, operation, ok := strings.Cut(value, "/")
	return ok && service != "" && operation != "" && !strings.Contains(operation, "/")
}
