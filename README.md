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
implementation supports local request/reply and pub/sub over Unix sockets using FlatBuffers.

Possible future directions include Tailscale/tailcat for IoT-style device
connectivity and QUIC for high-throughput data such as video. These are hypotheses
to evaluate, not chosen dependencies or committed architecture. References for
that exploration include the IETF [Media over QUIC (MoQ) work](https://datatracker.ietf.org/wg/moq/documents/)
and [RTP over QUIC (RoQ) draft](https://datatracker.ietf.org/doc/draft-ietf-avtcore-rtp-over-quic/).
High-throughput transport remains out of scope for the current implementation.

The current communication scope is local request/reply and publish/subscribe through
`connectd`. See [ZeroMQ Guide reading notes](docs/zguide.md) for the pattern
tradeoffs and proposed semantics; no ZeroMQ dependency is used.

See [local messaging examples](docs/examples.md) for runnable demos.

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
cmd/<name>/server.go           Daemon setup, where needed
internal/messaging/             Request routing and topic subscriptions
internal/cliapp/               Shared signals, error reporting, and exit codes
```

Keep flag parsing in `command.go` and pass ordinary Go values and contexts to
the implementation. Each `newCommand` call returns fresh CLI state. Reusable
library APIs stay outside `internal/`.

## connectd

Run `make build` and start `./bin/connectd --socket /tmp/connectd.sock`.
See [transport and schema generation](docs/transport.md) for wire details and
[local messaging examples](docs/examples.md) for clients and service providers.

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
