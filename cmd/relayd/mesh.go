package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strconv"

	"tailscale.com/derp"
	"tailscale.com/derp/derphttp"
	"tailscale.com/derp/derpserver"
	"tailscale.com/net/netmon"
)

func newMeshClients(relay *derpserver.Server, peers []meshPeer) ([]*derphttp.Client, error) {
	clients := make([]*derphttp.Client, 0, len(peers))
	for _, peer := range peers {
		host := net.JoinHostPort(peer.Hostname, strconv.Itoa(int(peer.DERPPort)))
		client, err := derphttp.NewClient(relay.PrivateKey(), "https://"+host+"/derp", func(format string, args ...any) {
			slog.Debug("DERP mesh", "peer", host, "detail", fmt.Sprintf(format, args...))
		}, netmon.NewStatic())
		if err != nil {
			for _, client := range clients {
				client.Close()
			}
			return nil, fmt.Errorf("configure DERP mesh peer %q: %w", host, err)
		}
		client.MeshKey = relay.MeshKey()
		clients = append(clients, client)
	}
	return clients, nil
}

func watchMeshPeer(ctx context.Context, relay *derpserver.Server, client *derphttp.Client) {
	host := client.String()
	client.RunWatchConnectionLoop(ctx, relay.PublicKey(), func(format string, args ...any) {
		slog.Info("DERP mesh", "peer", host, "detail", fmt.Sprintf(format, args...))
	}, func(present derp.PeerPresentMessage) {
		relay.AddPacketForwarder(present.Key, client)
	}, func(gone derp.PeerGoneMessage) {
		relay.RemovePacketForwarder(gone.Peer, client)
	}, func(err error) {
		if ctx.Err() == nil {
			slog.Debug("DERP mesh disconnected", "peer", host, "error", err)
		}
	})
}
