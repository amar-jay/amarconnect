# amarconnect

A Go library with executable commands. Requires Go 1.26 or later.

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
