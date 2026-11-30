# Inter-device reads

Each device runs its local Unix socket independently. An optional `[network]`
section in `project.toml` adds mutual TLS over TCP. Use a deployment CA and
give each broker a certificate valid for both TLS client and server use with
its own DNS SAN. Protect the private key with filesystem permissions.

```toml
[services]
wifi = "/run/amarconnect-wifi/wifid.sock"

[network]
read_calls = ["wifi/status"]
listen = "192.168.1.20:7443"
certificate = "tls/device-a.pem"
private_key = "tls/device-a.key"
ca = "tls/ca.pem"

[network.peers.device-b]
address = "192.168.1.21:7443"
identity = "device-b.robots.example"
allow_calls = ["wifi/status"]
allow_topics = ["motion.acceleration"]
```

Certificate paths are relative to the config file. The peer entry grants the
named peer permission to read **from this device**. Configure the reciprocal
peer on the other device and grant only the access that device should expose.
With all peer listeners omitted, the broker is outbound-only. An omitted
peer address makes that entry inbound-only. The exact DNS SAN identifies the peer
even when its TCP address is an IP. TLS 1.3 and ALPN `amarconnect/1` are required.

When upgrading a broker that has peer `allow_calls` entries, list each granted
read operation in `network.read_calls` on the device that serves it. Run
`connectc validate --config project.toml` to check the updated configuration
and peer policy before deployment. Deploy the configuration with the new
broker since older brokers reject the new key. Topic grants continue to use
`allow_topics`.

## Create a peer certificate bundle

For a demo, build `connectc` and pass the DNS identities you use in
`project.toml`:

```sh
make build
./bin/connectc certs --out tls device-a.amarconnect.test device-b.amarconnect.test
```

This demo command creates a fresh CA and peer bundle, then discards the CA
signing key. For a persistent project, create a CA once and issue peer bundles
from it:

```sh
./bin/connectc certs init-ca --out ca
mkdir -p tls
./bin/connectc certs issue --ca-dir ca --out tls/device-a device-a.amarconnect.test
./bin/connectc certs issue --ca-dir ca --out tls/device-b device-b.amarconnect.test
```

The CA directory is created with mode `0700`; `ca.key` is mode `0600`. Keep
that unencrypted signing key offline or in a secret manager; back it up
securely and do not distribute it to devices. The CA certificate defaults to
3650 days and peer certificates to 30 days; each command accepts `--days` to
change its lifetime. Each peer bundle contains the shared `ca.pem` and one
`.pem`/`.key` pair per identity, named from its first DNS label. The full DNS
name is in the certificate SAN, with both client and server TLS usages enabled.
Issued bundles never contain `ca.key`; the CA directory also keeps the serial
counter for subsequent issuance.

## Optional QUIC fallback

Use `make connectd-full` and run `bin/connectd-full` for QUIC or Tailcat.

Set `quic_listen` in the receiving broker's `[network]` table and
`quic_address` in the originating broker's entry for that peer. Both take
explicit UDP host:port values, such as `"192.168.1.21:7444"`. Keep the peer's
TCP `address` configured.

TCP/TLS remains the first choice. When a fallback address is configured, a
new TCP connection has up to two seconds to connect. A refusal, unreachable
address, or connect timeout permits a single QUIC attempt within the existing
five-second request budget. TLS handshake errors, authorization errors, and
failures after a request starts do not trigger fallback. QUIC uses the same
certificate identity and read permissions, with ALPN `amarconnect-quic/1`.
Each QUIC connection carries one request and reply. The next request tries
TCP first again.

The receiver's UDP endpoint must be reachable. NAT or firewalls may require
UDP forwarding. A failed UDP listener leaves Unix and TCP serving available.

## Optional Tailcat fallback

The full broker embeds Tailcat. DERP introduces the peers, then Tailcat
attempts direct UDP hole punching and can relay traffic when that fails.
To run your own DERP server, follow the [relayd setup](relayd.md).
For backup relays and a stable region, see [managed DERP maps](relayd.md#use-a-managed-derp-map).
Use the [Tailcat CLI](https://github.com/tailscale/tailcat#saved-keys) once to
provision identities:

```sh
# Receiver
tailcat genkey --key=default --fixed-region
# Originator
tailcat genkey --client --key=client-default
```

Keep the printed receiver address private. Copy it to a file on the
originator, and copy the printed client public node key to the receiver's
peer configuration. Install private keys and address files with mode
`0600`. Paths below are relative to each device's `project.toml`.

Receiver:

```toml
[network.tailcat]
server_key_file = "secrets/default.private.json"
listen_port = 7443

[network.peers.device-a]
identity = "device-a.robots.example"
tailcat_node_key = "nodekey:REPLACE_WITH_CLIENT_PUBLIC_KEY"
allow_topics = ["motion.acceleration"]
```

Originator:

```toml
[network.tailcat]
client_key_file = "secrets/client-default.private.json"

[network.peers.device-b]
identity = "device-b.robots.example"
address = "192.168.1.21:7443"
quic_address = "192.168.1.21:7444"
tailcat_addr_file = "secrets/device-b.tailcat"
tailcat_port = 7443
```

Use the usual `[network]` certificate, private key, and CA settings on both
devices. The embedded listener serves only its virtual broker port. The
saved key, pre-shared key, and fixed DERP region keep the receiver address
stable across restarts. Restart the broker to load rotated keys or address
files. If upgrading from the loopback sidecar configuration, stop the
sidecar and replace `tailcat_address` with `tailcat_addr_file` and
`tailcat_port`.

With Tailcat configured, the broker gives QUIC one second to connect and
tries Tailcat only after eligible failures on both direct paths. The
five-second request deadline covers all attempts. A cold DERP connection
can use up the remaining time. A later read may succeed once the path is
established. Tailcat streams still use Amarconnect mutual TLS and the same
gateway permissions. Each request prefers TCP again, while the Tailcat
client can keep its underlying network session.

## Choosing a local endpoint

Configure a second socket for daemons that always communicate locally.
Aliases apply on the normal routed socket only. For example:

```toml
socket = "/run/amarconnect/routed.sock"
local_socket = "/run/amarconnect/local.sock"

[service_aliases.wifi]
peer = "device-b"

[topic_aliases."rover-b/motion.acceleration"]
peer = "device-b"
name = "motion.acceleration"
```

Set a daemon's broker endpoint to `local_socket` to bypass aliases and use
the broker's local services and topic cache directly. Both sockets share the
same local state. The local-only socket rejects explicit peer requests.
Use filesystem permissions to restrict a daemon to it if necessary.

On the routed socket, a matching alias takes precedence over a local name.
An omitted alias `name` keeps the requested name. Aliased service calls and
latest-value reads use the same API as local reads. Publishing or subscribing
to a remote topic alias returns `Unsupported`. During an outage an alias
returns the peer error, even if the local broker has a matching name.

An explicit peer address in the envelope also works on the routed socket
and bypasses aliases:

```go
reply, err := amarconnect.Exchange(ctx, "/tmp/connectd.sock", amarconnect.Message{
    Kind: amarconnect.KindCall, Peer: "device-b",
    Service: "wifi", Operation: "status",
})
```

For a latest-value lookup, use `KindLatest` and set `Topic`. Use generated
FlatBuffers bindings to decode the reply. Requests with neither an explicit peer nor a matching alias use local routing.
Remote calls carry no request payload. The receiving broker authorizes exact
service/operation pairs and topic names before checking its local routes or
cache. Declare eligible provider operations in `network.read_calls` and then
grant the exact operations to each peer through `allow_calls`. The broker
rejects a grant for an operation outside the declared read list. Add the
declaration when upgrading an older config with `allow_calls`. Inbound
forwarding, publishing, and subscriptions are rejected.

The originating broker pools four TLS connections per peer by default, with
one request in flight per connection. Set `max_connections` in that peer's
TOML table to a value from 1 to 32. Omit it or set it to zero to use the
default. Up to 16 requests can wait for an outbound slot per peer. Further
requests receive `ResourceExhausted`. Each request is independently authorized.
Dialing, handshaking, waiting for a pool slot, and exchanging frames share a
five-second budget. The receiver bounds each request separately. A dropped
caller closes its outbound connection, and remote work remains bounded by the
relative request deadline.

Idle outbound connections expire after 15 seconds. The receiving broker
closes idle connections after 30 seconds. There are independent global limits
of 32 inbound and outbound connections, including idle connections. Timeouts
and incomplete replies discard the connection. A read that hits a stale
connection returns an error, and a subsequent read can open a fresh one.
Local Unix traffic continues independently of peer failures. If a configured
peer credential file is missing or access is denied at startup, the broker
logs the error and serves local requests. Remote reads return `Unavailable`.
Restore access to the file and restart the broker to enable peer networking.
Invalid configuration and malformed credentials fail startup.

Peers negotiate ALPN `amarconnect/1`. The originating broker only pools a
connection when the peer advertises reuse in its reply. Older peers continue
using one request per connection.


The broker shares a limit of 256 connections across its Unix, TCP/TLS, and QUIC listeners
and its outbound provider and peer dials. Up to 192 connections can be inbound,
leaving space for outbound work. Open pooled TLS connections count until they
close. When the shared budget is full, the listener closes the newly accepted
connection. Unix and TCP listeners wait 250 ms before accepting again. Outbound dials return
`ResourceExhausted` when no slot is available. Unix and TLS listeners also
wait 250 ms before retrying descriptor exhaustion. These limits count
connections. Listening sockets and other process descriptors are separate.

The broker shares a 64 MiB budget for inbound wire-frame buffers, including
replies from provider and peer calls. It reserves bytes before allocating the
frame body and releases the reservation when the request finishes. If an
incoming request cannot reserve space, its connection closes. A provider or
peer reply that cannot reserve space fails the call with `ResourceExhausted`.
The per-frame limit remains 4 MiB. This budget covers receive buffers.
Retained publications, decoded values, and encoding buffers use separate
memory.
