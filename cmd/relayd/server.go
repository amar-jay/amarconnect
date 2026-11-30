package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/amar-jay/amarconnect/internal/transport"
	"golang.org/x/sync/errgroup"
	"tailscale.com/derp/derpserver"
	"tailscale.com/net/stunserver"
	"tailscale.com/tailcfg"
)

func serve(ctx context.Context, cfg config, configPath string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	group, ctx := errgroup.WithContext(ctx)
	reloads := make(chan os.Signal, 1)
	signal.Notify(reloads, syscall.SIGHUP)
	defer signal.Stop(reloads)

	public, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen for DERP: %w", err)
	}
	defer public.Close()
	status, err := net.Listen("tcp", cfg.StatusListen)
	if err != nil {
		return fmt.Errorf("listen for relay status: %w", err)
	}
	defer status.Close()

	var stun *stunserver.STUNServer
	if cfg.STUNListen != "" {
		stun = stunserver.New(ctx)
		if err := stun.Listen(cfg.STUNListen); err != nil {
			return fmt.Errorf("listen for STUN: %w", err)
		}
	}

	relay := derpserver.New(cfg.nodeKey, func(format string, args ...any) {
		slog.Debug("DERP", "detail", fmt.Sprintf(format, args...))
	})
	defer relay.Close()
	meshKey := cfg.meshKey.String()
	if cfg.meshKey.IsZero() {
		var secret [32]byte
		rand.Read(secret[:])
		meshKey = hex.EncodeToString(secret[:])
	}
	if err := relay.SetMeshKey(meshKey); err != nil {
		return fmt.Errorf("configure DERP mesh: %w", err)
	}
	mesh, err := newMeshClients(relay, cfg.MeshPeers)
	if err != nil {
		return err
	}
	relay.SetVerifyClientURL("http://" + status.Addr().String() + "/admit")
	relay.SetVerifyClientURLFailOpen(false)
	rate := relay.UpdateRateLimits(derpserver.RateConfig{
		PerClientRateLimitBytesPerSec: cfg.PerClientBytesPerSecond,
		PerClientRateBurstBytes:       cfg.PerClientBurstBytes,
	})
	derpMetrics := relay.ExpVar(true)
	policy := &admissionPolicy{}
	policy.allowed.Store(&cfg.allowed)

	var rejected atomic.Uint64
	admin := http.NewServeMux()
	admin.HandleFunc("POST /admit", func(w http.ResponseWriter, r *http.Request) {
		var request tailcfg.DERPAdmitClientRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request); err != nil {
			http.Error(w, "invalid admission request", http.StatusBadRequest)
			return
		}
		allowed := policy.allows(request.NodePublic)
		if !allowed {
			rejected.Add(1)
			slog.Warn("DERP node denied", "node", request.NodePublic, "source", request.Source)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(tailcfg.DERPAdmitClientResponse{Allow: allowed})
	})
	admin.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			DERP               json.RawMessage `json:"derp"`
			RejectedAdmissions uint64          `json:"rejected_admissions"`
			AdmissionReloads   uint64          `json:"admission_reloads"`
			RevocationRequests uint64          `json:"revocation_requests"`
		}{
			DERP:               json.RawMessage(derpMetrics.String()),
			RejectedAdmissions: rejected.Load(),
			AdmissionReloads:   policy.reloads.Load(),
			RevocationRequests: policy.revocations.Load(),
		})
	})

	mux := http.NewServeMux()
	mux.Handle("GET /derp", derpserver.Handler(relay))
	mux.HandleFunc("GET /derp/probe", derpserver.ProbeHandler)
	mux.HandleFunc("GET /derp/latency-check", derpserver.ProbeHandler)
	mux.HandleFunc("GET /derpmap.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cfg.derpMap)
	})
	var protocols http.Protocols
	protocols.SetHTTP1(true) // DERP upgrades take over the HTTP/1 connection.
	https := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       15 * time.Second,
		MaxHeaderBytes:    16 << 10,
		Protocols:         &protocols,
		TLSConfig: &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cfg.certificate},
		},
	}
	statusHTTP := &http.Server{
		Handler:           admin,
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       15 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}

	group.Go(func() error {
		return serveError(ctx, "DERP HTTPS", https.ServeTLS(limitedListener{
			Listener: public,
			ctx:      transport.WithConnectionBudget(ctx, cfg.MaxConnections, cfg.MaxConnections),
		}, "", ""))
	})
	group.Go(func() error {
		return serveError(ctx, "relay status", statusHTTP.Serve(status))
	})
	if stun != nil {
		group.Go(func() error { return serveError(ctx, "STUN", stun.Serve()) })
	}
	for _, client := range mesh {
		group.Go(func() error {
			watchMeshPeer(ctx, relay, client)
			return nil
		})
	}
	group.Go(func() error {
		return serveError(ctx, "DERP admission control", policy.run(ctx, relay, configPath, reloads))
	})
	group.Go(func() error {
		<-ctx.Done()
		https.Close()
		for _, client := range mesh {
			client.Close()
		}
		// The DERP server owns upgraded connections after HTTP hands them off.
		err := relay.Close()
		statusHTTP.Close()
		return err
	})
	slog.Info("DERP relay ready", "listen", public.Addr(), "status", status.Addr(), "stun", cfg.STUNListen,
		"hostname", cfg.Hostname, "region", cfg.RegionID, "node", relay.PublicKey(),
		"max_connections", cfg.MaxConnections, "per_client_bytes_per_second", rate.PerClientRateLimitBytesPerSec,
		"per_client_burst_bytes", rate.PerClientRateBurstBytes)
	return group.Wait()
}

type limitedListener struct {
	net.Listener
	ctx context.Context
}

func (l limitedListener) Accept() (net.Conn, error) {
	return transport.Accept(l.ctx, l.Listener)
}

func serveError(ctx context.Context, name string, err error) error {
	if err == nil || errors.Is(err, http.ErrServerClosed) || ctx.Err() != nil {
		return nil
	}
	return fmt.Errorf("serve %s: %w", name, err)
}
