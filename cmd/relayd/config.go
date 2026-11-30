package main

import (
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/amar-jay/amarconnect/internal/transport"
	"github.com/pelletier/go-toml/v2"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"
)

type config struct {
	Listen                  string               `toml:"listen"`
	StatusListen            string               `toml:"status_listen"`
	STUNListen              string               `toml:"stun_listen"`
	Hostname                string               `toml:"hostname"`
	RegionID                tailcfg.DERPRegionID `toml:"region_id"`
	Certificate             string               `toml:"certificate"`
	PrivateKey              string               `toml:"private_key"`
	NodeKeyFile             string               `toml:"node_key_file"`
	MeshKeyFile             string               `toml:"mesh_key_file"`
	MeshPeers               []meshPeer           `toml:"mesh_peers"`
	AllowNodes              []string             `toml:"allow_nodes"`
	MaxConnections          int                  `toml:"max_connections"`
	PerClientBytesPerSecond uint64               `toml:"per_client_bytes_per_second"`
	PerClientBurstBytes     uint64               `toml:"per_client_burst_bytes"`

	certificate tls.Certificate
	nodeKey     key.NodePrivate
	meshKey     key.DERPMesh
	allowed     nodeSet
	derpMap     tailcfg.DERPMap
}

type meshPeer struct {
	Hostname string `toml:"hostname"`
	DERPPort uint16 `toml:"derp_port"`
	STUNPort uint16 `toml:"stun_port"`
}

func loadConfig(path string) (config, error) {
	cfg, err := decodeConfig(path)
	if err != nil {
		return cfg, err
	}
	if err := cfg.validate(filepath.Dir(path)); err != nil {
		return cfg, fmt.Errorf("relay config %q: %w", path, err)
	}
	return cfg, nil
}

func decodeConfig(path string) (config, error) {
	cfg := config{
		Listen:                  ":443",
		StatusListen:            "127.0.0.1:0",
		RegionID:                900,
		MaxConnections:          128,
		PerClientBytesPerSecond: 4 << 20,
		PerClientBurstBytes:     256 << 10,
	}
	f, err := os.Open(path)
	if err != nil {
		return cfg, fmt.Errorf("open relay config: %w", err)
	}
	defer f.Close()
	if err := toml.NewDecoder(f).DisallowUnknownFields().Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("decode relay config %q: %w", path, err)
	}
	return cfg, nil
}

func (cfg *config) validate(dir string) error {
	_, derpPort, err := parseListen(cfg.Listen, false)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	host, _, err := parseListen(cfg.StatusListen, true)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("status_listen must use a loopback IP and numeric port")
	}
	stunPort := -1
	if cfg.STUNListen != "" {
		_, stunPort, err = parseListen(cfg.STUNListen, false)
		if err != nil {
			return fmt.Errorf("stun_listen: %w", err)
		}
	}
	if !transport.ValidPeerIdentity(cfg.Hostname) || !cfg.RegionID.IsValid() {
		return fmt.Errorf("hostname must be a lowercase DNS name and region_id a valid positive ID")
	}
	if cfg.MaxConnections <= 0 || cfg.PerClientBytesPerSecond == 0 || cfg.PerClientBurstBytes == 0 {
		return fmt.Errorf("connection and bandwidth limits must be positive")
	}
	cfg.allowed, err = parseAllowedNodes(cfg.AllowNodes)
	if err != nil {
		return err
	}
	if cfg.Certificate == "" || cfg.PrivateKey == "" || cfg.NodeKeyFile == "" {
		return fmt.Errorf("certificate, private_key, and node_key_file are required")
	}
	cfg.certificate, err = tls.LoadX509KeyPair(relativeTo(dir, cfg.Certificate), relativeTo(dir, cfg.PrivateKey))
	if err != nil {
		return fmt.Errorf("load relay TLS credentials: %w", err)
	}
	leaf := cfg.certificate.Leaf
	if err := leaf.VerifyHostname(cfg.Hostname); err != nil {
		return fmt.Errorf("validate relay certificate: %w", err)
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return fmt.Errorf("relay certificate is outside its validity period")
	}
	cfg.nodeKey, err = readNodeKey(relativeTo(dir, cfg.NodeKeyFile))
	if err != nil {
		return fmt.Errorf("load DERP key: %w", err)
	}
	region := &tailcfg.DERPRegion{
		RegionID: cfg.RegionID, RegionCode: "amarconnect", RegionName: "Amarconnect",
		Nodes: []*tailcfg.DERPNode{{
			Name: cfg.Hostname, RegionID: cfg.RegionID, HostName: cfg.Hostname,
			DERPPort: derpPort, STUNPort: stunPort,
		}},
	}
	if (cfg.MeshKeyFile == "") != (len(cfg.MeshPeers) == 0) {
		return fmt.Errorf("mesh_key_file and mesh_peers must be configured together")
	}
	if len(cfg.MeshPeers) != 0 {
		data, err := readPrivateKeyFile(relativeTo(dir, cfg.MeshKeyFile))
		if err != nil {
			return fmt.Errorf("load DERP mesh key: %w", err)
		}
		cfg.meshKey, err = key.ParseDERPMesh(string(data))
		if err != nil || cfg.meshKey.IsZero() {
			return fmt.Errorf("mesh_key_file must contain a nonzero 64-digit hexadecimal key")
		}
	}
	seen := map[string]bool{cfg.Hostname: true}
	for i := range cfg.MeshPeers {
		peer := &cfg.MeshPeers[i]
		if !transport.ValidPeerIdentity(peer.Hostname) || seen[peer.Hostname] {
			return fmt.Errorf("mesh peer %d must use a unique lowercase DNS hostname different from this relay", i+1)
		}
		seen[peer.Hostname] = true
		if peer.DERPPort == 0 {
			peer.DERPPort = 443
		}
		stunPort := int(peer.STUNPort)
		if stunPort == 0 {
			stunPort = -1
		}
		region.Nodes = append(region.Nodes, &tailcfg.DERPNode{
			Name: peer.Hostname, RegionID: cfg.RegionID, HostName: peer.Hostname,
			DERPPort: int(peer.DERPPort), STUNPort: stunPort,
		})
	}
	cfg.derpMap.Regions = map[tailcfg.DERPRegionID]*tailcfg.DERPRegion{cfg.RegionID: region}
	return nil
}

func parseAllowedNodes(values []string) (nodeSet, error) {
	if values == nil {
		return nil, fmt.Errorf("allow_nodes must be set")
	}
	nodes := make(nodeSet, len(values))
	for i, value := range values {
		var pub key.NodePublic
		if err := pub.UnmarshalText([]byte(value)); err != nil || pub.IsZero() {
			return nil, fmt.Errorf("allow_nodes entry %d must be a Tailcat public node key", i+1)
		}
		nodes[pub] = struct{}{}
	}
	return nodes, nil
}

func parseListen(addr string, allowZero bool) (string, int, error) {
	host, port, err := net.SplitHostPort(addr)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || (!allowZero && number == 0) {
		return "", 0, fmt.Errorf("expected a host:port with a numeric port")
	}
	return host, int(number), nil
}

func relativeTo(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}
