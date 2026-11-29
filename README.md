# amarconnect

A Go library with executable commands. Requires Go 1.22 or later.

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

`connectd` is a minimal Unix socket server. It sends `Hello, world!` followed by a
newline to each client, then closes the connection.

```sh
make build
./bin/connectd --socket /tmp/connectd.sock
./bin/connectd --help
```

From another terminal, connect with `nc -U /tmp/connectd.sock`. Stop the server
with Ctrl+C or SIGTERM; it removes its socket on shutdown. An existing socket
path causes startup to fail rather than being overwritten.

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
