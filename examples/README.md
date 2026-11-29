# Two Amarconnect projects

`a/` and `b/` emulate two devices on one Linux machine. A runs `hellod`.
B runs `wifid` and `motiond`. Each has its own `project.toml`, schemas, and
generated bindings, and Go module. Each module uses the repository root as
a local Amarconnect dependency through its `go.mod`. Wi-Fi and motion schemas are copied into both projects
because they are the contract shared over the network.

From the repository root, build and create the loopback demo certificates:

```sh
make build
sh examples/create-certs.sh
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

The `hellod serve` and `wifid serve` commands load `project.toml` from their
working directory. Use `--config` to select another file. If you override a
service socket with `--socket`, the broker's route must point at that socket.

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

The certificate script creates short-lived demo credentials under the ignored
`examples/tls/` directory. The loopback address in the example config
simulates the network link between devices.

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
