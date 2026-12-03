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
outside the current scope. Local request/reply and pub/sub use FlatBuffers over
Unix sockets. See the [ZeroMQ Guide reading notes](docs/zguide.md) for the
messaging patterns.

Authorized peer reads use TCP/TLS. The full broker also supports optional
QUIC and embedded Tailcat fallbacks.
Tailcat attempts NAT hole punching and can relay traffic when a direct path
is unavailable. See [inter-device reads](docs/network.md) for configuration.
Use the standalone [relayd](docs/relayd.md) to host a DERP relay for your fleet.

See [local messaging examples](docs/examples.md) for runnable demos.

## Development

```sh
make build
make test
make vet
```

`make test` and `make vet` check the QUIC, Tailcat, full broker, and relay
modules. These checks require Go 1.27.4 or later. Run `go test ./...` and
`go vet ./...` from the repository root to check the root module on Go 1.26.

Keep reusable library code in the root package or subpackages. Add each binary
as a `package main` under `cmd/<name>/`. `make build` writes commands from the
root module to `bin/<name>`. Use `make relayd` for the separate relay module.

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

Run `make build` and start `./bin/connectd` for Unix and TCP/TLS. The
`make connectd-lite` target builds the same broker as `bin/connectd-lite`.
Use `make connectd-full` with Go 1.27.4 or later to build `bin/connectd-full`
with QUIC and embedded Tailcat.
See [transport and schema generation](docs/transport.md) for wire details and
[local messaging examples](docs/examples.md) for clients and service providers.

Daemons use `log/slog` with the standard text handler at INFO level, writing to
stderr. `connectc` uses concise console diagnostics with automatic terminal colors;
use `NO_COLOR=1` for plain output. Command results go to stdout.
See [connectc](docs/connectc.md) for its commands and output.

Run `connectc units` to generate systemd units for `connectd` and a
project's daemons, including the groups or capabilities each one needs. See
[Run a project under systemd](docs/systemd.md). Read logs with `journalctl -u connectd.service -f`. The text handler's level and
attributes appear in the journal message; they are not native journal fields or
priorities.

Run `make help` for all targets. Override `GO` or `BIN_DIR` as needed, for example
`make build BIN_DIR=dist`. Go build variables work too, such as
`GOOS=linux GOARCH=amd64 make build`.

Projects import `github.com/amar-jay/amarconnect`. See
[Start a project](docs/examples.md#start-a-project) to scaffold a new Go module
using a local checkout or a versioned installation.
