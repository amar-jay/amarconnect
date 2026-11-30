//go:build ignore

// The smoke test builds this fixture with the embedded Tailcat module's dependencies.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/derp/derpserver"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"
	"tailscale.com/types/logger"
)

const relayPort = 8443

func main() {
	var err error
	switch os.Getenv("AMARCONNECT_SMOKE_MODE") {
	case "provision":
		err = provision(os.Getenv("AMARCONNECT_SMOKE_DIR"), os.Getenv("AMARCONNECT_SMOKE_DERP_HOST"))
	case "relay":
		err = serveRelay()
	default:
		err = errors.New("expected the provision or relay smoke test mode")
	}
	if err != nil {
		slog.Error("smoke test fixture", "error", err)
		os.Exit(1)
	}
}

func provision(dir, host string) error {
	if dir == "" || host == "" {
		return errors.New("demo credential directory and relay hostname are required")
	}
	server := tailcat.NewPrivateKey()
	server.Public.Region = []*tailcfg.DERPRegion{{
		RegionID:   1,
		RegionCode: "smoke",
		Nodes: []*tailcfg.DERPNode{{
			Name:     "smoke-relay",
			RegionID: 1,
			HostName: host,
			DERPPort: relayPort,
			STUNPort: -1,
		}},
	}}
	client := tailcat.NewPrivateKey()
	serverDir := filepath.Join(dir, "b", "project", "secrets")
	clientDir := filepath.Join(dir, "c", "project", "secrets")
	if err := writeKey(filepath.Join(serverDir, "server.private.json"), server); err != nil {
		return err
	}
	if err := writeKey(filepath.Join(clientDir, "client.private.json"), client); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(clientDir, "device-b.tailcat"), []byte(server.Public.Addr()), 0o600); err != nil {
		return err
	}
	fmt.Println(client.Private.Public())
	return nil
}

func writeKey(path string, key *tailcat.PrivateKey) error {
	data, err := json.Marshal(key)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func serveRelay() error {
	relay := derpserver.New(key.NewNode(), logger.Discard)
	defer relay.Close()
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", relayPort))
	if err != nil {
		return err
	}
	defer listener.Close()
	server := &http.Server{
		Handler:           derpserver.Handler(relay),
		ReadHeaderTimeout: 5 * time.Second,
	}
	slog.Info("smoke test DERP relay ready")
	return server.ServeTLS(listener, "/demo/tls/smoke-relay.pem", "/demo/tls/smoke-relay.key")
}
