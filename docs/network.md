# Inter-device reads

Each device runs its local Unix socket independently. An optional `[network]`
section in `project.toml` adds mutual TLS over TCP. Use a deployment CA and
give each broker a certificate valid for both TLS client and server use with
its own DNS SAN. Protect the private key with filesystem permissions.

```toml
[network]
listen = "192.168.1.20:7443"
certificate = "tls/device-a.pem"
private_key = "tls/device-a-key.pem"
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
An omitted listen address makes this broker outbound-only. An omitted peer
address makes that entry inbound-only. The exact DNS SAN identifies the peer
even when its TCP address is an IP. TLS 1.3 and ALPN `amarconnect/1` are required.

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
cache. Only include read-only operations in `allow_calls`. Inbound forwarding,
publishing, and subscriptions are rejected.

Each TCP connection carries one request and reply and uses bounded local time
budgets. TCP dialing, handshake, and exchange share at most five seconds on
the originating broker. The receiver also limits each connection to five
seconds. There are independent limits of 32 inbound and outbound connections.
If a remote connection fails or the TCP listener cannot bind, the Unix socket
continues serving. A subsequent read opens a fresh connection.
