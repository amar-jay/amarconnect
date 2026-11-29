# amarconnect

A Go library with executable commands. Requires Go 1.26 or later.

Amarconnect aims to be a template for robotics projects in which each device
operates independently, with Linux services managing GPS, motion sensors, Wi-Fi,
cameras, and other capabilities. Services exchange information locally through
the device's shared `connectd`, which also manages secure TCP connections to
other devices' `connectd` instances; a gateway controls what crosses device
boundaries so each remote device receives only information it is authorized to
access. Local services keep working when the network is unavailable. Different
information needs different communication patterns, including request/reply and
publish/subscribe, taking inspiration from the ZeroMQ Guide without using a
ZeroMQ library: transient motion readings can be dropped because newer readings
replace them; state such as Wi-Fi status needs a way to query the current value
and catch up after a missed update, even if nothing changes again; and commands
need replies describing their outcomes, with a missing reply leaving the outcome
unknown rather than proving failure. High-throughput payloads such as video are
outside the current scope. This is the intended architecture; the current
implementation is a minimal local gRPC `Hello` service.

Possible future directions include Tailscale/tailcat for IoT-style device
connectivity and QUIC for high-throughput data such as video. These are hypotheses
to evaluate, not chosen dependencies or committed architecture. References for
that exploration include the IETF [Media over QUIC (MoQ) work](https://datatracker.ietf.org/wg/moq/documents/)
and [RTP over QUIC (RoQ) draft](https://datatracker.ietf.org/doc/draft-ietf-avtcore-rtp-over-quic/).
High-throughput transport remains out of scope for the current implementation.

The next communication scope is local request/reply and publish/subscribe through
`connectd`. See [ZeroMQ Guide reading notes](docs/zguide.md) for the pattern
tradeoffs and proposed semantics; no ZeroMQ dependency is used.

## Development

```sh
make build
make test
make vet
```

Keep reusable library code in the root package or subpackages. Add each binary
as a `package main` under `cmd/<name>/`; `make build` discovers these directories
and writes their binaries to `bin/<name>`.

All executables use `github.com/urfave/cli/v3`. Follow this layout for new commands:

```text
cmd/<name>/main.go             Process entry point; calls cliapp.Run
cmd/<name>/command.go          CLI flags and actions
cmd/<name>/server.go           Server implementation, where needed
internal/cliapp/               Shared signals, error reporting, and exit codes
```

Keep flag parsing in `command.go` and pass ordinary Go values and contexts to
the implementation. Each `newCommand` call returns fresh CLI state. Reusable
library APIs stay outside `internal/`.

## connectd

`connectd` serves `connect.v1.ConnectService` over a Unix socket using gRPC.
Its `Hello` RPC accepts a name and returns a greeting, defaulting to `Hello, world!`.
The service contract and generated Go client/server bindings live in
`api/connect/v1/`.

```sh
make build
./bin/connectd --socket /tmp/connectd.sock
./bin/connectd --help
```

Call it with a gRPC client, for example with `grpcurl` installed:

```sh
grpcurl -plaintext -unix -import-path . -proto api/connect/v1/connect.proto \
  -d '{"name":"robot"}' /tmp/connectd.sock connect.v1.ConnectService/Hello
```

Go services can use `connectv1.NewConnectServiceClient` with a connection created
by `grpc.NewClient("unix:///tmp/connectd.sock",
grpc.WithTransportCredentials(insecure.NewCredentials()))`. Import the bindings
as `connectv1 "amarconnect/api/connect/v1"` and the client packages
`google.golang.org/grpc` and `google.golang.org/grpc/credentials/insecure`.
The local Unix socket uses plaintext transport.

Stop the server with Ctrl+C or SIGTERM; it allows active RPCs up to five seconds
to finish and removes its socket. An existing socket path causes startup to fail
rather than being overwritten.

After editing the proto file, run `make proto` (requires `protoc` installed).
The target installs pinned Go generators into `bin/` and regenerates the bindings.
Generated files are committed so normal builds do not require protobuf tools.

Commands use `log/slog` with the standard text handler at INFO level, writing to
stderr. The shared CLI runner initializes logging; command code uses `slog.Info`,
`slog.Warn`, and `slog.Error` with structured attributes.

For a systemd service, set these options under `[Service]`:

```ini
StandardOutput=journal
StandardError=journal
SyslogIdentifier=connectd
```

Read logs with `journalctl -u connectd.service -f`. The text handler's level and
attributes appear in the journal message; they are not native journal fields or
priorities.

Run `make help` for all targets. Override `GO` or `BIN_DIR` as needed, for example
`make build BIN_DIR=dist`. Go build variables work too, such as
`GOOS=linux GOARCH=amd64 make build`.

The module path is currently `amarconnect`. Before publishing, change it to the
repository's full import path (for example, `github.com/owner/amarconnect`) and
update any imports accordingly.
