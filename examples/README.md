# Example projects

`examples/` contains small, consumer-side Go projects that show how independent
device daemons can use Amarconnect. They are illustrative projects, not part of
the Amarconnect library or required services. Each device has its own Go module,
`project.toml`, daemons, schemas, and generated bindings. The examples simulate
robotics capabilities; they do not require hardware.

Together, the four projects demonstrate local request/reply and pub/sub,
recoverable state, transient telemetry, and authorized reads between devices:

| Project | Daemons | What it illustrates |
|---|---|---|
| [`a/`](a/) — Device A | `hellod` | A local service and pub/sub demo, plus a client that combines Wi-Fi state and motion data read from B. |
| [`b/`](b/) — Device B | `wifid`, `motiond` | A stateful Wi-Fi provider with a cached, recoverable snapshot, and a motion publisher whose newer samples supersede older ones. |
| [`c/`](c/) — Device C | `monitord` | A separate monitoring client that reads B's Wi-Fi and motion data through the full broker's Tailcat fallback. |
| [`d/`](d/) — Device D | `quicmonitord` | A separate monitoring client that reads the same data through the full broker's QUIC fallback. |

Each device runs its own `connectd`; services communicate with that local
broker over a Unix socket. A reads B over mutually authenticated TCP/TLS. C
uses the full broker and is configured to exercise Tailcat when its direct TCP
and QUIC paths are unavailable. D uses the full broker and exercises QUIC
after its TCP connection attempt fails. The [Docker smoke test](smoke-test.sh)
puts all four projects in separate containers and routes C's Tailcat traffic
through `relayd`.

The Go modules currently use a local `replace` directive to build against the
Amarconnect checkout at the repository root. This keeps the examples useful
while developing the library; they are not standalone templates for publishing
or installing an Amarconnect release.

## Run A and B locally

From the repository root, build the CLI and broker, generate a demo
certificate bundle, and build the two projects:

```sh
make build
make connectd-lite connectd-full
./bin/connectc certs --out examples/tls \
  device-a.amarconnect.test \
  device-b.amarconnect.test
make -C examples/a build
make -C examples/b build
```

`connectc certs` creates a new CA and certificates for both brokers. Generate
the complete bundle together; each project reads its certificate paths from
`project.toml`. B uses its QUIC listener, so it runs `connectd-full`; A uses
the lite `connectd` binary.

Start the brokers and daemons in separate terminals:

```sh
# Terminal 1, repository root
./bin/connectd --config examples/a/project.toml

# Terminal 2, repository root
./bin/connectd-full --config examples/b/project.toml

# Terminal 3, repository root
go -C examples/a run ./hellod serve

# Terminals 4 and 5, repository root
go -C examples/b run ./wifid serve
go -C examples/b run ./motiond publish
```

Then try the local greeting/pub-sub flow and the remote status read:

```sh
go -C examples/a run ./hellod demo
go -C examples/b run ./wifid enable
go -C examples/a run ./hellod status
```

`hellod demo` exercises a local typed call, a subscription snapshot and update,
and a latest-value read. `hellod status` combines a Wi-Fi call and the latest
motion sample from B. To inspect B's state and telemetry directly, use
`go -C examples/b run ./wifid watch` or
`go -C examples/b run ./motiond watch`.

This is a local-machine topology for trying the projects, not a production
deployment recipe. The checked-in configs use loopback endpoints and
demonstration certificates. For network configuration, peer permissions, and
certificate guidance, see [`docs/network.md`](../docs/network.md).

## Device C: remote monitoring

C is a separate project and daemon; it is not a helper embedded in A or B.
`monitord` reads B through C's local broker, so C remains an ordinary Amarconnect
consumer while the broker selects a remote transport. Its config and receiver
template are under [`c/`](c/). The repeatable setup for C's temporary
credentials and relay map is handled by the smoke test rather than by a
standalone manual runner.

## Device D: QUIC monitoring

D runs `quicmonitord` as another independent client daemon. Its configuration makes the TCP
peer endpoint unavailable and uses B's QUIC listener, demonstrating QUIC
fallback for a normal client of the local broker. See the [D walkthrough](d/README.md)
for the local setup. The Docker smoke test also verifies this path.

## Run the smoke test in Docker

From the repository root, run the full integration smoke test:

```sh
sh examples/smoke-test.sh
```

It requires Go, Make, OpenSSL 3 or later, and a working local Docker daemon. The
script builds all four projects, `connectd-full`, `connectc`, and `relayd`,
then provisions temporary certificates and Tailcat identities. It runs the
devices and relay infrastructure in containers and checks that:

- A can read B over TCP/TLS, D can read B over QUIC after its TCP connection
  fails, and C can read B through Tailcat and the DERP relay mesh after its
  direct paths fail.
- Local messaging continues during a peer-network outage, and A can read B
  again after connectivity returns.
- Relay admission rejects an unlisted node, and reloading the allowlist
  revokes existing sessions without disconnecting other authorized sessions.
- Devices follow managed DERP map updates, retain the last valid map when an
  update is invalid, and recover when a relay is lost or returns.

The test creates temporary containers, networks, and credentials, then removes
them on exit. Set `GO` to select a Go executable or `DEMO_IMAGE` to choose a
different container image.

## Schemas and project walkthroughs

Each project keeps its FlatBuffers schemas in `schema/` and checked-in generated
bindings in `gen/` or beside its daemon code. If you change a schema, regenerate
that project's bindings from the repository root:

```sh
make -C examples/a bindings CONNECTC=../../bin/connectc
make -C examples/b bindings CONNECTC=../../bin/connectc
make -C examples/c bindings CONNECTC=../../bin/connectc
make -C examples/d bindings CONNECTC=../../bin/connectc
```

See the individual [A](a/README.md), [B](b/README.md), [C](c/README.md), and
[D](d/README.md) walkthroughs for project-specific details. For a new project scaffold, start
with [`docs/examples.md`](../docs/examples.md); the examples here are meant to
show how consumer projects use the library, not to define the only way to
structure an application.
