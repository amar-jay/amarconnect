# Run a fleet relay

`relayd` provides a DERP rendezvous and forwarding service for Amarconnect
devices using embedded Tailcat. Run it on a host that both peers can reach.
The peers keep their own Tailcat private identities and Amarconnect mTLS
credentials. Each receiving broker continues to enforce its peer read grants.

## Build and configure the relay

Build with Go 1.27.4 or later. From the repository root, create a persistent
DERP key in the relay's deployment directory.

```sh
make relayd
mkdir -p relay
./bin/relayd init-key relay/derp.key
```

Use a TLS certificate for the relay's DNS hostname, including any
intermediate certificates it needs to serve. Install the certificate and
private key beside `relay.toml`, and make the private files readable by the
relay service account. Keep `derp.key` across restarts. Devices using a private
CA must trust that CA when fetching the map and connecting to the relay.

On the dialing device, use Tailcat to generate a client identity once.
Add the printed public node key to `allow_nodes` on the relay.

```sh
tailcat genkey --client --key=./client.private.json
```

Save the following as `relay/relay.toml`. Paths resolve relative to that
file. Use the public port in `listen` so the advertised port matches the
one devices can reach. Set `stun_listen` to enable UDP endpoint discovery for
Tailcat.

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

Validate and start the relay. Run it under a service account with permission
to bind the chosen port. For example, systemd can grant
`CAP_NET_BIND_SERVICE` for port 443.

```sh
./bin/relayd --config relay/relay.toml --check-config
./bin/relayd --config relay/relay.toml
```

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
in `allow_nodes`, then restart `relayd` to apply the list. Configure the devices
with their existing [Tailcat fields in `project.toml`](network.md#optional-tailcat-fallback).
Install `server.private.json` on the receiver, and `client.private.json` and
`device-b.tailcat` on the dialing device. The receiving broker also needs the
dialing device's public node key in `tailcat_node_key`.

The saved identities and fixed region keep the address stable across process
restarts. Reprovision the address when changing its embedded hostname or port.
The Tailcat CLI is only needed when creating the device identities. The full
broker uses embedded Tailcat at runtime.

## Operate and verify

Use the loopback status listener to check sessions, forwarded bytes, and
rejected connections. The counters reset when the process restarts.

```sh
curl -fsS http://127.0.0.1:8080/metrics
```

`derp.gauge_clients_local` counts connected node keys, `derp.bytes_sent`
counts relayed payload bytes, and `rejected_admissions` counts denied
connection attempts.
`SIGTERM` shuts down HTTPS and disconnects active DERP sessions. The
[Docker smoke test](../examples/README.md#run-the-smoke-test-in-docker)
checks packet forwarding, admission, and reconnect behavior in isolation.
