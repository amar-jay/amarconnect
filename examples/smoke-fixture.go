//go:build ignore

// The smoke test builds this fixture with the embedded Tailcat module's dependencies.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/derp/derphttp"
	"tailscale.com/net/netmon"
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
	case "reject":
		err = reject(os.Getenv("AMARCONNECT_SMOKE_DERP_HOST"))
	case "stats":
		err = stats()
	default:
		err = errors.New("expected the provision, reject, or stats smoke test mode")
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
	server.Public.RegionID = 900
	address := server.Public
	address.RegionID = 0
	address.Region = []*tailcfg.DERPRegion{{
		RegionID:   900,
		RegionCode: "amarconnect",
		Nodes: []*tailcfg.DERPNode{{
			Name:     "smoke-relay",
			RegionID: 900,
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
	if err := os.WriteFile(filepath.Join(clientDir, "device-b.tailcat"), []byte(address.Addr()), 0o600); err != nil {
		return err
	}
	fmt.Println(server.Private.Public())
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

func reject(host string) error {
	c, err := derphttp.NewClient(key.NewNode(), fmt.Sprintf("https://%s:%d/derp", host, relayPort), logger.Discard, netmon.NewStatic())
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err = c.Connect(ctx); err == nil {
		_, err = c.Recv()
	}
	if err == nil {
		return errors.New("unexpected DERP message for an unlisted node")
	}
	return ctx.Err()
}

func stats() error {
	client := http.Client{Timeout: time.Second}
	response, err := client.Get("http://127.0.0.1:8080/metrics")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("relay metrics returned %s", response.Status)
	}
	var metrics struct {
		DERP struct {
			LocalClients int    `json:"gauge_clients_local"`
			BytesSent    uint64 `json:"bytes_sent"`
			MeshPackets  uint64 `json:"packets_forwarded_out"`
		} `json:"derp"`
		Rejected uint64 `json:"rejected_admissions"`
	}
	if err := json.NewDecoder(response.Body).Decode(&metrics); err != nil {
		return err
	}
	fmt.Println(metrics.DERP.LocalClients, metrics.DERP.BytesSent, metrics.Rejected, metrics.DERP.MeshPackets)
	return nil
}
