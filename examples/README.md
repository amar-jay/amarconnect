# Amarconnect examples

`a/` and `b/` emulate two devices on one Linux machine. A runs `hellod`.
B runs `wifid` and `motiond`. Each has its own `project.toml`, schemas, and
generated bindings, and Go module. Each module uses the repository root as
a local Amarconnect dependency through its `go.mod`. Wi-Fi and motion schemas are copied into both projects
because they are the contract shared over the network.

[Example C](c/README.md) adds an independent `monitord` daemon and Go module.
C reads B over embedded Tailcat while A continues to use TCP/TLS.

## Run A and B over TCP/TLS

From the repository root, build and create the loopback demo certificates with OpenSSL 3 or later:

```sh
make build
./bin/connectc certs --out examples/tls device-a.amarconnect.test device-b.amarconnect.test
```

Each device uses one broker socket. The `[services]` entries point at the
request/reply daemons running on that device. Motiond publishes directly to
B's broker, so it needs no local service entry.

Start these commands in separate terminals:

```sh
./bin/connectd --config examples/a/project.toml
./bin/connectd --config examples/b/project.toml
go -C examples/a run ./hellod serve
go -C examples/b run ./wifid serve
go -C examples/b run ./motiond publish
```

The daemons and their client commands read endpoints from `project.toml` in
their working directory. Change `socket` for the broker endpoint or edit
`[services]` for provider endpoints.

Once motiond has published a sample, run:

```sh
go -C examples/b run ./wifid enable
go -C examples/a run ./hellod status
```

Hellod uses A's broker socket and reads B's Wi-Fi state and latest motion
sample through the aliases in A's config. Repeat the status call within 15
seconds to reuse its TLS connection. B grants A only those two reads.
Stopping B's broker makes the remote status call fail. A can still serve its
own greeting demo with `go -C examples/a run ./hellod demo`.

Regenerate each project's bindings separately:

```sh
make -C examples/a bindings CONNECTC=../../bin/connectc
make -C examples/b bindings CONNECTC=../../bin/connectc
```

The demo certificates are stored under the ignored `examples/tls/`
directory. Reuse the matching bundle on subsequent runs. The loopback
address in the example config simulates the network link between devices.
See the [certificate guide](../docs/network.md#create-a-peer-certificate-bundle)
for bundle options.

## Run the smoke test in Docker

From the repository root, with a local Docker daemon, Go 1.27.4 or later,
Make, and OpenSSL 3 or later, run:

```sh
sh examples/smoke-test.sh
```

The script builds and runs A, B, and C in separate containers. A reads B's
Wi-Fi and motion data over TCP/TLS, and C reads the same data over embedded
Tailcat through `relayd`. B and C are on separate networks and start on
different relays, which forces their traffic through the DERP mesh.

The script disconnects B from A's network, checks that A's local greeting
and pub/sub still work, and verifies that C can still read B over Tailcat.
It reconnects B and checks that A can read fresh status again. It also checks
relay admission, revokes active sessions on both relays while authorized
sessions stay open, reports cold and warm read times, and verifies failover and
recovery without restarting either broker or changing the saved peer files.
It publishes live DERP map changes to move both brokers to a new endpoint
and checks that the previous route survives an invalid map. During the
staggered move, it checks the first read after the receiver switches.
Containers, networks, and temporary credentials are removed on exit.

Set `GO` to select a Go executable or `DEMO_IMAGE` to override the default
`debian:bookworm-slim` image.
