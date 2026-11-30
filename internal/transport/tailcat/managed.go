package tailcat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	"github.com/amar-jay/amarconnect/internal/transport"
	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
)

type managedMap struct {
	url     string
	refresh time.Duration
	routes  *tunnels
}

func (t *tailcatTransport) serveManaged(ctx context.Context, slots chan struct{}, handler transport.PeerHandler) error {
	managed := t.managed
	required := make(map[tailcfg.DERPRegionID]struct{})
	if managed.routes.server != nil {
		required[managed.routes.server.RegionID] = struct{}{}
	}
	for _, peer := range managed.routes.peers {
		required[peer.region] = struct{}{}
	}
	if len(required) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.stopManaged = cancel
	t.mu.Unlock()

	httpClient := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 || req.URL.Scheme != "https" || req.URL.User != nil {
				return errors.New("invalid DERP map redirect")
			}
			return nil
		},
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	var current *tailcfg.DERPMap
	var etag string
	warned := false
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
		next, tag, err := managed.fetch(ctx, httpClient, required, etag)
		if err == nil && next != nil && !reflect.DeepEqual(current, next) {
			if !t.retireActive() {
				return nil
			}
			var applied bool
			applied, err = t.startMap(ctx, next, slots, handler)
			if err == nil {
				if !applied {
					return nil
				}
				current = next
				slog.Info("Tailcat DERP map applied")
			} else if current != nil && ctx.Err() == nil {
				restored, restoreErr := t.startMap(ctx, current, slots, handler)
				if !restored {
					current, etag = nil, ""
					err = errors.Join(err, restoreErr)
				}
			}
		}
		delay := managed.refresh
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if !warned {
				slog.Warn("Tailcat DERP map unavailable; retrying", "error", err, "have_map", current != nil)
				warned = true
			}
			if current == nil {
				delay = min(delay, 2*time.Second)
			}
		} else {
			etag = tag
			if warned {
				slog.Info("Tailcat DERP map fetch recovered")
				warned = false
			}
		}
		timer.Reset(delay)
	}
}

func (m *managedMap) fetch(ctx context.Context, client *http.Client, required map[tailcfg.DERPRegionID]struct{}, etag string) (*tailcfg.DERPMap, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.url, nil)
	if err != nil {
		return nil, "", err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := client.Do(req)
	if err != nil {
		// Configured map URLs may contain private query parameters.
		return nil, "", errors.New("could not fetch DERP map over HTTPS")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified && etag != "" {
		return nil, etag, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("DERP map returned HTTP %d", resp.StatusCode)
	}
	const maxMapSize = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMapSize+1))
	if err != nil {
		return nil, "", fmt.Errorf("read DERP map: %w", err)
	}
	if len(data) > maxMapSize {
		return nil, "", errors.New("DERP map exceeds 8 MiB")
	}
	var decoded tailcfg.DERPMap
	if err := json.Unmarshal(data, &decoded); err != nil {
		return nil, "", errors.New("invalid DERP map JSON")
	}
	selected := &tailcfg.DERPMap{Regions: make(map[tailcfg.DERPRegionID]*tailcfg.DERPRegion, len(required))}
	for id := range required {
		region := decoded.Regions[id]
		if region == nil || region.RegionID != id {
			return nil, "", fmt.Errorf("DERP map is missing region %d", id)
		}
		if err := validateRegion(region); err != nil {
			return nil, "", err
		}
		selected.Regions[id] = region
	}
	return selected, resp.Header.Get("ETag"), nil
}

func validateRegion(region *tailcfg.DERPRegion) error {
	names := make(map[string]bool, len(region.Nodes))
	hasRelay := false
	for _, node := range region.Nodes {
		if node == nil || node.RegionID != region.RegionID || node.Name == "" || names[node.Name] ||
			!validRelayHost(node.HostName) || node.InsecureForTests || node.DERPPort < 0 || node.DERPPort > 65535 ||
			node.STUNPort < -1 || node.STUNPort > 65535 {
			return fmt.Errorf("DERP region %d contains an invalid node", region.RegionID)
		}
		names[node.Name] = true
		hasRelay = hasRelay || !node.STUNOnly
	}
	if !hasRelay {
		return fmt.Errorf("DERP region %d has no relay nodes", region.RegionID)
	}
	return nil
}

func validRelayHost(host string) bool {
	return net.ParseIP(host) != nil || transport.ValidPeerIdentity(strings.TrimSuffix(strings.ToLower(host), "."))
}

// Retire the old tunnels before starting any with the same node identities.
func (t *tailcatTransport) retireActive() bool {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return false
	}
	previous := t.active
	t.active = nil
	t.mu.Unlock()
	previous.close()
	return true
}

func (t *tailcatTransport) startMap(ctx context.Context, next *tailcfg.DERPMap, slots chan struct{}, handler transport.PeerHandler) (bool, error) {
	managed := t.managed
	data, err := json.Marshal(next)
	if err != nil {
		return false, err
	}
	candidate := &tunnels{peers: make(map[string]tailcatPeer, len(managed.routes.peers))}
	for name, spec := range managed.routes.peers {
		candidate.peers[name] = tailcatPeer{
			port: spec.port, region: spec.region, reannounce: new(atomic.Bool),
			client: &tailcat.Client{
				Key: spec.client.Key, Server: spec.client.Server, Logf: discardTailcatLog,
				DERPMapURL: managed.url, DERPMapCache: pinnedMap(data),
			},
		}
	}
	if spec := managed.routes.server; spec != nil {
		candidate.server = &tailcat.Server{
			Key: spec.Key, PresharedKey: spec.PresharedKey, Hybrid: spec.Hybrid,
			Region: next.Regions[spec.RegionID].Clone(), AllowClient: spec.AllowClient, Logf: discardTailcatLog,
		}
		listener, err := t.listen(ctx, candidate.server)
		if err != nil {
			candidate.close()
			return false, errors.New("could not start Tailcat listener with the new DERP map")
		}
		listenCtx, cancel := context.WithCancel(ctx)
		candidate.cancel = cancel
		candidate.done = make(chan struct{})
		go func() {
			defer close(candidate.done)
			if err := t.tls.ServeTLS(listenCtx, listener, slots, 5*time.Second, t.identify, transport.ServeTLSRequests(30*time.Second, handler)); err != nil && listenCtx.Err() == nil {
				slog.Error("Tailcat peer listener failed", "error", err)
			}
		}()
	}
	t.mu.Lock()
	if t.closed || ctx.Err() != nil {
		t.mu.Unlock()
		candidate.close()
		return false, nil
	}
	t.active = candidate
	t.mu.Unlock()
	return true, nil
}

// Both a newly activated and a lazily started client use this generation's map.
// It stays fresh for Tailcat; the broker alone fetches and replaces snapshots.
type pinnedMap []byte

func (m pinnedMap) Get(string) ([]byte, string, time.Time, bool) {
	return m, "", time.Now(), true
}

func (pinnedMap) Put(string, []byte, string) error { return nil }
