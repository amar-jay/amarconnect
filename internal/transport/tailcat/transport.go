package tailcat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/amar-jay/amarconnect/api/frame"
	"github.com/amar-jay/amarconnect/internal/transport"
	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"
)

type tailcatPeer struct {
	client     *tailcat.Client
	port       uint16
	region     tailcfg.DERPRegionID
	reannounce *atomic.Bool
}

type tunnels struct {
	server *tailcat.Server
	peers  map[string]tailcatPeer
	cancel context.CancelFunc
	done   chan struct{}
}

type tailcatTransport struct {
	tls         *transport.PeerTLS
	identify    func([]string) (string, error)
	mu          sync.RWMutex
	closed      bool
	port        uint16
	active      *tunnels
	managed     *managedMap
	stopManaged context.CancelFunc
}

// New configures the embedded Tailcat peer transport.
func New(settings transport.TailcatConfig, dir string, credentials *transport.PeerTLS, identify func([]string) (string, error)) (transport.TailcatTransport, error) {
	if (settings.ServerKeyFile == "") != (settings.ListenPort == 0) {
		return nil, errors.New("Tailcat requires server_key_file and listen_port together")
	}
	if settings.DERPMapURL != "" {
		u, err := url.Parse(settings.DERPMapURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return nil, errors.New("Tailcat derp_map_url must be an HTTPS URL without user information or a fragment")
		}
	}
	if settings.DERPMapRefreshSeconds != 0 && settings.DERPMapURL == "" {
		return nil, errors.New("Tailcat derp_map_refresh_seconds requires derp_map_url")
	}
	regionID := tailcfg.DERPRegionID(settings.DERPRegionID)
	if regionID != 0 && (settings.DERPMapURL == "" || !regionID.IsValid()) {
		return nil, errors.New("Tailcat derp_region_id must be a valid positive ID and requires derp_map_url")
	}
	var clientKey key.NodePrivate
	if settings.ClientKeyFile != "" {
		identity, err := readIdentity(dir, settings.ClientKeyFile)
		if err != nil {
			return nil, fmt.Errorf("Tailcat client identity: %w", err)
		}
		clientKey = identity.Private
	}
	routes := &tunnels{peers: make(map[string]tailcatPeer)}
	backend := &tailcatTransport{tls: credentials, identify: identify, port: settings.ListenPort, active: routes}
	if settings.DERPMapURL != "" {
		refresh := time.Duration(settings.DERPMapRefreshSeconds) * time.Second
		if refresh == 0 {
			refresh = 30 * time.Second
		}
		backend.managed = &managedMap{url: settings.DERPMapURL, refresh: refresh, routes: routes}
		backend.active = nil
	}
	allowed := make(map[key.NodePublic]bool)
	for name, peer := range settings.Routes {
		if peer.NodeKey != "" {
			var public key.NodePublic
			if err := public.UnmarshalText([]byte(peer.NodeKey)); err != nil || public.IsZero() {
				return nil, fmt.Errorf("peer %q: invalid Tailcat node key", name)
			}
			allowed[public] = true
		}
		if peer.AddrFile == "" && peer.Port == 0 {
			continue
		}
		if peer.AddrFile == "" || peer.Port == 0 || clientKey.IsZero() {
			return nil, fmt.Errorf("peer %q: Tailcat requires tailcat_addr_file, tailcat_port, and client_key_file", name)
		}
		data, err := readPrivateFile(dir, peer.AddrFile)
		if err != nil {
			return nil, fmt.Errorf("peer %q: Tailcat address file: %w", name, err)
		}
		address := tailcat.Addr(strings.TrimSpace(string(data)))
		info, err := tailcat.ParseAddr(address)
		if err != nil {
			return nil, fmt.Errorf("peer %q: invalid Tailcat address file", name)
		}
		if settings.DERPMapURL != "" {
			if err := useManagedRegion(&info, regionID); err != nil {
				return nil, fmt.Errorf("peer %q: %w", name, err)
			}
			address = info.Addr()
		}
		routes.peers[name] = tailcatPeer{
			client: &tailcat.Client{Server: address, Key: clientKey, Logf: discardTailcatLog},
			port:   peer.Port,
			region: info.RegionID,
		}
	}
	if settings.ListenPort == 0 {
		if len(allowed) != 0 {
			return nil, errors.New("Tailcat node keys require a Tailcat listener")
		}
		return backend, nil
	}
	if len(allowed) == 0 {
		return nil, errors.New("Tailcat listener requires at least one peer tailcat_node_key")
	}

	identity, err := readIdentity(dir, settings.ServerKeyFile)
	if err != nil {
		return nil, fmt.Errorf("Tailcat server identity: %w", err)
	}
	info := identity.Public
	if info.PresharedKey.IsZero() || len(info.Region) > 1 ||
		(len(info.Region) == 0 && info.RegionID <= 0) ||
		(len(info.Region) == 1 && (info.Region[0] == nil || len(info.Region[0].Nodes) == 0)) {
		return nil, errors.New("Tailcat server identity requires a pre-shared key and a fixed DERP region")
	}
	if settings.DERPMapURL != "" {
		if err := useManagedRegion(&info, regionID); err != nil {
			return nil, fmt.Errorf("Tailcat server identity: %w", err)
		}
	}
	routes.server = &tailcat.Server{
		Key: identity.Private, PresharedKey: info.PresharedKey, Hybrid: info.Hybrid,
		RegionID: info.RegionID, Logf: discardTailcatLog,
		AllowClient: func(public key.NodePublic) bool { return allowed[public] },
	}
	if len(info.Region) == 1 {
		routes.server.Region = info.Region[0]
	}
	return backend, nil
}

// A managed map changes the relay endpoints without changing saved identities.
func useManagedRegion(info *tailcat.ConnInfo, fallback tailcfg.DERPRegionID) error {
	if info.RegionID == 0 {
		// An embedded address omits its original region ID from the wire encoding.
		info.RegionID = fallback
	}
	if !info.RegionID.IsValid() {
		return errors.New("Tailcat derp_map_url requires a fixed region ID in the identity or derp_region_id in the configuration")
	}
	info.Region = nil
	return nil
}

func discardTailcatLog(string, ...any) {}

func readPrivateFile(dir, path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > 64<<10 {
		return nil, errors.New("expected a private regular file (0600 or stricter, at most 64 KiB)")
	}
	return io.ReadAll(io.LimitReader(file, 64<<10))
}

func readIdentity(dir, path string) (tailcat.PrivateKey, error) {
	var identity tailcat.PrivateKey
	data, err := readPrivateFile(dir, path)
	if err != nil {
		return identity, err
	}
	if err := json.Unmarshal(data, &identity); err != nil || identity.Private.IsZero() {
		return identity, errors.New("invalid Tailcat private identity")
	}
	return identity, nil
}

func (t *tailcatTransport) listen(ctx context.Context, server *tailcat.Server) (net.Listener, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return server.Listen(ctx, "tcp", ":"+strconv.Itoa(int(t.port)))
}

func (t *tailcatTransport) dialTunnel(ctx context.Context, name string) (net.Conn, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.closed {
		return nil, net.ErrClosed
	}
	if t.active == nil {
		return nil, &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "Tailcat DERP map is unavailable"}
	}
	peer, ok := t.active.peers[name]
	if !ok {
		return nil, errors.New("Tailcat peer is not configured")
	}
	// The receiver may have rebuilt its tunnel since this client registered.
	if peer.reannounce != nil && peer.reannounce.Swap(false) {
		if _, err := peer.client.Ping(ctx); err != nil {
			peer.reannounce.Store(true)
			return nil, err
		}
	}
	conn, err := peer.client.DialTCPPort(ctx, peer.port)
	if err != nil && peer.reannounce != nil {
		peer.reannounce.Store(true)
	}
	return conn, err
}

func (t *tailcatTransport) Dial(ctx context.Context, endpoint, identity string, _ time.Duration) (net.Conn, error) {
	return t.tls.DialTLS(ctx, identity, func() (net.Conn, error) {
		return t.dialTunnel(ctx, endpoint)
	})
}

func (t *tailcatTransport) Serve(ctx context.Context, slots chan struct{}, handler transport.PeerHandler) error {
	if t.managed != nil {
		return t.serveManaged(ctx, slots, handler)
	}
	warned := false
	return transport.RetryUnavailable(ctx, func(_ func()) error {
		t.mu.RLock()
		if t.closed || t.active.server == nil {
			t.mu.RUnlock()
			return nil
		}
		listener, err := t.listen(ctx, t.active.server)
		t.mu.RUnlock()
		if err == nil {
			slog.Info("Tailcat peer listener ready")
			return t.tls.ServeTLS(ctx, listener, slots, 5*time.Second, t.identify, transport.ServeTLSRequests(30*time.Second, handler))
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if !warned {
			slog.Warn("Tailcat listener is unavailable; retrying")
			warned = true
		}
		return &transport.ReplyError{Code: frame.ErrorCodeUnavailable, Message: "Tailcat listener is unavailable"}
	})
}

func (t *tailcatTransport) Close() {
	t.mu.Lock()
	t.closed = true
	active := t.active
	t.active = nil
	stop := t.stopManaged
	t.stopManaged = nil
	t.mu.Unlock()
	if stop != nil {
		stop()
	}
	active.close()
}

func (r *tunnels) close() {
	if r == nil {
		return
	}
	if r.cancel != nil {
		r.cancel()
	}
	if r.server != nil {
		r.server.Close()
	}
	for _, peer := range r.peers {
		peer.client.Close()
	}
	if r.done != nil {
		<-r.done
	}
}
