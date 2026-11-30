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

## Run the network checks in Docker

With Docker, Go, and OpenSSL available, run from the repository root:

```sh
sh examples/run-containers.sh
```

The script runs A and B in separate containers on a private bridge network.
It disconnects B from the network while both brokers stay running, checks
that A's local demo still works, then reconnects B and checks remote status.
It removes the containers, network, and temporary credentials on exit.
Set `GO` to a Go binary or `DEMO_IMAGE` to a base image if needed.
