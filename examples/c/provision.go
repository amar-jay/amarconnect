//go:build ignore

// The demo runs this helper with the embedded Tailcat module's dependencies.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/tailscale/tailcat"
)

func main() {
	dir := os.Getenv("AMARCONNECT_EXAMPLE_C_DIR")
	if dir == "" {
		slog.Error("demo credential directory is required")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	err := provision(ctx, dir)
	cancel()
	if err != nil {
		slog.Error("provision Tailcat demo", "error", err)
		os.Exit(1)
	}
}

func provision(ctx context.Context, dir string) error {
	server := tailcat.NewPrivateKey()
	server.Public.RegionID = -1 // Select a DERP region and embed it in the address.
	if err := server.Public.Expand(ctx, tailcat.ExpandForServer); err != nil {
		return fmt.Errorf("select DERP region: %w", err)
	}
	client := tailcat.NewPrivateKey()
	serverDir := filepath.Join(dir, "b", "secrets")
	clientDir := filepath.Join(dir, "c", "secrets")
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
