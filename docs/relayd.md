# Run a fleet relay

`relayd` provides a DERP rendezvous and forwarding service for Amarconnect
devices using embedded Tailcat. Run it on a host that both peers can reach.
The peers keep their own Tailcat private identities and Amarconnect mTLS
credentials. Each receiving broker continues to enforce its peer read grants.

## Build and configure the relay

Build with Go 1.27.4 or later. From the repository root, build and install the
relay binary:

```sh
make relayd
sudo install -o root -g root -m 0755 bin/relayd /usr/local/bin/relayd
```

Use a TLS certificate for the relay's DNS hostname, including any
intermediate certificates it needs to serve. Devices using a private CA must
trust that CA when fetching the map and connecting to the relay.

On the dialing device, use Tailcat to generate a client identity once.
Add the printed public node key to `allow_nodes` on the relay.

```sh
tailcat genkey --client --key=./client.private.json
```

Save the following as `relay/relay.toml`. Paths resolve relative to that
file. For the systemd installation below, change the credential paths to the
absolute paths shown. Use the public port in `listen` so the advertised port
matches the one devices can reach. Set `stun_listen` to enable UDP endpoint
discovery for Tailcat.

```toml
listen = ":443"
hostname = "relay.robots.example"
region_id = 900
certificate = "fullchain.pem"
private_key = "tls.key"
node_key_file = "derp.key"
allow_nodes = ["nodekey:REPLACE_WITH_CLIENT_PUBLIC_KEY"]

status_listen = "127.0.0.1:8080"
# stun_listen = ":3478"
max_connections = 128
per_client_bytes_per_second = 4194304
per_client_burst_bytes = 262144
```

For a foreground run, validate and start the relay directly. For a persistent
host deployment, use the systemd unit below. It grants only
`CAP_NET_BIND_SERVICE` for the default port 443.

```sh
./bin/relayd --config relay/relay.toml --check-config
./bin/relayd --config relay/relay.toml
```

## Install as a systemd service

The [example unit](../examples/systemd/relayd.service) runs `relayd` as a
dedicated, non-login `relayd` user. It allows writes only to the private
temporary directory and restricts network address families to Unix and IP
sockets. The status listener remains on loopback. Install the binary and
create the account and root-controlled configuration directories:

```sh
sudo useradd --system --user-group --no-create-home \
  --home-dir /nonexistent --shell /usr/sbin/nologin relayd
sudo install -d -o root -g relayd -m 0750 /etc/amarconnect-relayd
sudo install -d -o root -g relayd -m 0750 /etc/amarconnect-relayd/tls
```

Install the certificate chain and TLS private key so the service can read
them, but cannot replace them. Keep the parent directories owned by root and
not writable by `relayd`:

```sh
sudo install -o relayd -g relayd -m 0400 fullchain.pem \
  /etc/amarconnect-relayd/tls/fullchain.pem
sudo install -o relayd -g relayd -m 0400 tls.key \
  /etc/amarconnect-relayd/tls/tls.key
```

Generate the DERP node key once and keep it across restarts. Its file must be
owned by the service account and mode `0600` or stricter; placing it in a
root-owned, non-writable directory lets the service read it without being able
to replace it:

```sh
tmpdir=$(mktemp -d)
trap 'rm -rf -- "$tmpdir"' EXIT
/usr/local/bin/relayd init-key "$tmpdir/derp.key"
sudo install -o relayd -g relayd -m 0400 "$tmpdir/derp.key" \
  /etc/amarconnect-relayd/derp.key
```

Configure absolute credential paths and keep the status endpoint loopback-only:

```toml
listen = ":443"
status_listen = "127.0.0.1:8080"
hostname = "relay.robots.example"
region_id = 900
certificate = "/etc/amarconnect-relayd/tls/fullchain.pem"
private_key = "/etc/amarconnect-relayd/tls/tls.key"
node_key_file = "/etc/amarconnect-relayd/derp.key"
allow_nodes = ["nodekey:REPLACE_WITH_CLIENT_PUBLIC_KEY"]
```

Install the config as root-owned and readable by the service group, then
install and enable the unit:

```sh
sudo install -o root -g relayd -m 0640 relay.toml \
  /etc/amarconnect-relayd/relay.toml
sudo install -o root -g root -m 0644 examples/systemd/relayd.service \
  /etc/systemd/system/relayd.service
sudo systemctl daemon-reload
sudo systemctl enable --now relayd.service
```

The unit validates configuration and credentials before every start. Check
startup and shutdown logs with `journalctl -u relayd.service`. Permit inbound
TCP on the configured DERP port from devices and mesh peers. If STUN is
enabled, permit its configured UDP port too. Do not expose the loopback status
port through a firewall or proxy. A host-local monitoring agent can query it:

```sh
curl -fsS http://127.0.0.1:8080/metrics
systemctl is-active relayd.service
```

The unit reload action sends `SIGHUP`, which reloads only `allow_nodes`; use
`systemctl reload relayd.service` after atomically replacing that config.
Certificate, listener, and mesh changes require a restart. After installing
renewed TLS credentials, validate and restart:

```sh
sudo -u relayd /usr/local/bin/relayd \
  --config /etc/amarconnect-relayd/relay.toml --check-config
sudo systemctl restart relayd.service
```

The status counters reset on restart. Back up the DERP node key securely and
preserve it when replacing the host or rotating TLS credentials: changing it
changes the relay's DERP identity.

## Provision the receiving device

Use the relay's DERP map to include the fixed region and endpoint in the saved
Tailcat identity. The address contains a pre-shared secret. Protect it and the
private identity with mode `0600`.

```sh
umask 077
tailcat genkey --key=./server.private.json --region=900 --embed-derp-map \
  --derpmap-url=https://relay.robots.example/derpmap.json > device-b.tailcat
jq -r '.Public.ServerPublic' server.private.json
```

Add the receiver's printed public node key alongside the dialing device's key
in `allow_nodes`, then [reload the allowlist](#reload-the-allowlist).
Configure the devices with their existing
[Tailcat fields in `project.toml`](network.md#optional-tailcat-fallback).
Install `server.private.json` on the receiver, and `client.private.json` and
`device-b.tailcat` on the dialing device. The receiving broker also needs the
dialing device's public node key in `tailcat_node_key`.

The saved identities and fixed region keep the address stable across process
restarts. Reprovision the address when changing its embedded hostname or port.
The Tailcat CLI is only needed when creating the device identities. The full
broker uses embedded Tailcat at runtime.

## Add a backup relay

Give each relay its own TLS credentials and DERP identity. Use the same
`region_id` and device `allow_nodes` on every relay in the region. Create a
shared mesh key once, distribute it to the relay hosts, and make it readable
only by the relay service account. Install it with owner `relayd`, mode
`0400`, in the root-owned configuration directory as described above. A relay
presenting this key is trusted to forward packets for its connected devices.

```sh
umask 077
openssl rand -hex 32 > mesh.key
```

In each `relay.toml`, set `mesh_key_file` alongside the other top-level
settings and add one `[[mesh_peers]]` entry for each other relay. For example,
the first relay lists the second:

```toml
mesh_key_file = "mesh.key"

[[mesh_peers]]
hostname = "relay2.robots.example"
derp_port = 443
# stun_port = 3478
```

The second relay lists the first. Each relay needs network access to the
others' DERP ports and must trust their TLS certificates. A relay's
`/derpmap.json` lists itself first and then its configured mesh peers. The
mesh carries packets when two devices connect to different relays.

## Use a managed DERP map

Set the HTTPS map URL on both brokers. For a fleet deployment, serve the
region map at a stable HTTPS endpoint that remains reachable during relay
maintenance. You can publish the map produced by `relayd` there.

```toml
[network.tailcat]
derp_map_url = "https://fleet.robots.example/derpmap.json"
derp_map_refresh_seconds = 30
```

Keep the existing Tailcat identity and address files. When moving an address
or identity with embedded relay details to a managed map, set
`derp_region_id = 900` under `[network.tailcat]` using the ID in the map. The
compact Tailcat address omits the original numeric region ID. When
provisioning new peers for a managed map, use `tailcat genkey --region=900`
without `--embed-derp-map` so the address carries the region ID directly.

The brokers fetch the map in the background at startup and refresh it every
30 seconds by default. Set `derp_map_refresh_seconds` to change the interval.
Failed fetches and invalid maps leave the last accepted map in use. If a
broker has yet to fetch a valid map, local Unix communication and direct
peer traffic are still available.

To introduce a new endpoint, publish the updated region under the same ID.
The brokers replace their Tailcat tunnels when a region they use changes,
while keeping their processes and saved identities. Keep the old endpoint
reachable until both brokers log `Tailcat DERP map applied` and a peer read
succeeds through the new relay. In-flight Tailcat reads can fail during the
switch. Local Unix sockets and direct TCP/TLS traffic continue independently.

If a warm managed Tailcat tunnel stalls while opening a connection, the
broker gives it a 500 ms probe when the call budget allows. It can then
rebuild the idle tunnel and try to connect within the remaining deadline.
The broker sends the peer request once, after the connection and mTLS
handshake succeed.

## Operate and verify

Use the loopback status listener to check sessions, forwarded bytes, and
rejected connections. The counters reset when the process restarts.

```sh
curl -fsS http://127.0.0.1:8080/metrics
```

`derp.gauge_clients_local` counts connected node keys, including relay mesh
and control clients. `derp.bytes_sent` counts relayed payload bytes, and
`rejected_admissions` counts denied connection attempts.
`derp.packets_forwarded_out` counts packets sent over the mesh.
`admission_reloads` counts successful allowlist reloads, and
`revocation_requests` counts requests to disconnect a revoked node.
`SIGTERM` shuts down HTTPS and disconnects active DERP sessions. The
[Docker smoke test](../examples/README.md#run-the-complete-scenario)
checks forwarding across two relays, allowlist reload and revocation,
failover, and a live endpoint replacement.

## Reload the allowlist

Update `allow_nodes` in the running relay's `relay.toml` and send it
`SIGHUP`. Write the new file to a temporary path and rename it into place
before sending the signal. For a systemd unit named `relayd.service`, use
`sudo systemctl kill --signal=HUP relayd.service`.

A valid reload takes effect for new connections and closes open DERP
sessions belonging to removed node keys. Other nodes keep their sessions.
An invalid reload logs `DERP allowlist reload rejected` and keeps the
previous allowlist. Use an explicit `allow_nodes = []` to deny all regular
node connections. Changes to listeners, certificates, and mesh settings
take effect at restart.

Apply the updated list to each relay in a mesh and check for
`DERP allowlist reloaded` on each host. Relay admission governs connections
to `relayd`. For device-wide revocation, update the receiving broker's peer
authorization too so it applies to direct paths.
