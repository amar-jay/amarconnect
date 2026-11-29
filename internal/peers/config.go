package peers

import (
	"fmt"
	"net"
	"strings"
)

type Config struct {
	Listen      string          `toml:"listen"`
	Certificate string          `toml:"certificate"`
	PrivateKey  string          `toml:"private_key"`
	CA          string          `toml:"ca"`
	Peers       map[string]Peer `toml:"peers"`
}

type Peer struct {
	Address     string   `toml:"address"`
	Identity    string   `toml:"identity"`
	AllowCalls  []string `toml:"allow_calls"`
	AllowTopics []string `toml:"allow_topics"`
}

func (config Config) validate() error {
	identities := make(map[string]bool)
	for name, peer := range config.Peers {
		if name == "" || !validIdentity(peer.Identity) || identities[peer.Identity] {
			return fmt.Errorf("peer %q requires a unique lowercase DNS identity", name)
		}
		identities[peer.Identity] = true
		if peer.Address != "" {
			host, port, err := net.SplitHostPort(peer.Address)
			if err != nil || host == "" || port == "" {
				return fmt.Errorf("peer %q requires a host:port address", name)
			}
		}
		for _, call := range peer.AllowCalls {
			service, operation, ok := strings.Cut(call, "/")
			if !ok || service == "" || operation == "" || strings.Contains(operation, "/") {
				return fmt.Errorf("peer %q: allow_calls entries must use service/operation", name)
			}
		}
	}
	return nil
}

func validIdentity(name string) bool {
	if len(name) > 253 || net.ParseIP(name) != nil {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '-' {
				return false
			}
		}
	}
	return true
}
