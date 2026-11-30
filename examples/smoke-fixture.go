//go:build ignore

// The smoke test builds this fixture with the embedded Tailcat module's dependencies.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/derp"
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
	case "session":
		err = watchSession(os.Getenv("AMARCONNECT_SMOKE_DERP_HOST"))
	case "stats":
		err = stats()
	case "map":
		err = serveMaps()
	case "forward":
		err = forwardTCP()
	default:
		err = errors.New("expected the provision, reject, session, stats, map, or forward smoke test mode")
	}
	if err != nil {
		slog.Error("smoke test fixture", "error", err)
		os.Exit(1)
	}
}

func forwardTCP() error {
	specs := strings.Split(os.Getenv("AMARCONNECT_SMOKE_FORWARD"), ",")
	if len(specs) == 0 || specs[0] == "" {
		return errors.New("TCP forward mappings are required")
	}
	for _, spec := range specs {
		portText, target, ok := strings.Cut(spec, "=")
		port, err := strconv.ParseUint(portText, 10, 16)
		if !ok || err != nil || port == 0 || target == "" {
			return fmt.Errorf("invalid TCP forward mapping %q", spec)
		}
		listener, err := net.Listen("tcp", net.JoinHostPort("", portText))
		if err != nil {
			return fmt.Errorf("listen for TCP forward on port %d: %w", port, err)
		}
		fmt.Printf("tcp forward ready port=%d target=%s\n", port, target)
		go func(listener net.Listener, target string, port uint16) {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				go forwardConnection(conn, target, uint16(port))
			}
		}(listener, target, uint16(port))
	}
	select {}
}

func forwardConnection(in net.Conn, target string, port uint16) {
	defer in.Close()
	out, err := net.DialTimeout("tcp", target, 5*time.Second)
	if err != nil {
		fmt.Printf("tcp forward failed port=%d target=%s error=%v\n", port, target, err)
		return
	}
	defer out.Close()
	fmt.Printf("tcp forward connected port=%d target=%s\n", port, target)
	go func() {
		_, _ = io.Copy(out, in)
		if conn, ok := out.(*net.TCPConn); ok {
			_ = conn.CloseWrite()
		}
	}()
	_, _ = io.Copy(in, out)
	if conn, ok := in.(*net.TCPConn); ok {
		_ = conn.CloseWrite()
	}
}

func serveMaps() error {
	mux := http.NewServeMux()
	for _, name := range []string{"b", "c"} {
		mux.HandleFunc("GET /"+name+".json", func(w http.ResponseWriter, r *http.Request) {
			data, err := os.ReadFile("/demo/maps/" + name + ".json")
			if err != nil {
				http.Error(w, "map unavailable", http.StatusServiceUnavailable)
				return
			}
			tag := fmt.Sprintf("\"%x\"", sha256.Sum256(data))
			w.Header().Set("ETag", tag)
			if r.Header.Get("If-None-Match") == tag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data)
		})
	}
	server := &http.Server{Addr: ":8443", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return server.ListenAndServeTLS("/demo/maps/fleet.pem", "/demo/maps/fleet.key")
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
	for _, name := range []string{"revocation-probe.key", "authorized-probe.key"} {
		if err := writeProbeKey(filepath.Join(clientDir, name)); err != nil {
			return err
		}
	}
	return nil
}

func writeProbeKey(path string) error {
	probe := key.NewNode()
	data, err := probe.MarshalText()
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	fmt.Println(probe.Public())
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
	c, err := testClient(host)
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

func watchSession(host string) error {
	c, err := testClient(host)
	if err != nil {
		return err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err := c.Connect(ctx); err != nil {
		return err
	}
	message, err := c.Recv()
	if err != nil {
		return err
	}
	if _, ok := message.(derp.ServerInfoMessage); !ok {
		return fmt.Errorf("expected DERP session greeting, got %T", message)
	}
	stop()
	fmt.Println("connected")
	for {
		if _, err := c.Recv(); err != nil {
			fmt.Println("disconnected")
			return nil
		}
	}
}

func testClient(host string) (*derphttp.Client, error) {
	node := key.NewNode()
	if path := os.Getenv("AMARCONNECT_SMOKE_DERP_KEY"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := node.UnmarshalText(data); err != nil {
			return nil, err
		}
	}
	return derphttp.NewClient(node, fmt.Sprintf("https://%s:%d/derp", host, relayPort), logger.Discard, netmon.NewStatic())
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
