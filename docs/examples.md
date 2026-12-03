# Example projects

The [four-device walkthrough](../examples/README.md) describes the simulated
robot system: B provides Wi-Fi state and acceleration, D fuses acceleration
with gyro readings, C evaluates and serves safety state, and A acts as an
operator console. Cross-device requests always pass through each device's
local broker; the Docker smoke test provisions the mTLS and Tailcat routes and
exercises the full topology.

The project-scaffolding instructions below use a separate Dining Philosophers
example to demonstrate typed request/reply and recoverable state.

## Start a project

With Go and `connectc` on PATH, initialize a project from a local checkout:

```sh
connectc init --amarconnect /path/to/amarconnect example.com/robot ./robot
cd robot
```

Omit the directory argument to initialize the current directory. The target
must be empty. `--amarconnect` adds a local Go module replacement; a versioned
`connectc` installed with
`go install github.com/amar-jay/amarconnect/cmd/connectc@VERSION` pins its own
module version when you omit that flag.

`connectc init` defaults to the `minimal` template. Select another built-in
starter with `--template`:

| Template | What it creates |
|---|---|
| `minimal` | One signal-aware daemon, project configuration, and Makefile. It has no schema, so it does not need binding generation. |
| `service` | A typed request/reply provider and client, plus a schema. |
| `stateful` | A state publisher and watcher demonstrating retained snapshots, stale updates, and resync. |
| `dining` | The three-philosopher typed request/reply and state example described below. |

For example:

```sh
connectc init --template service example.com/robot ./robot
```

For `service`, `stateful`, and `dining`, generate the FlatBuffers and messaging
bindings, validate the project, then build:

```sh
make bindings
go mod tidy
make validate
make
```

For `minimal`, run `go mod tidy`, `make validate`, and then `make`; no
binding-generation step is needed.

`make validate` runs `connectc validate` for the configured project file. It
checks project configuration and peer policy, codegen targets, generated
FlatBuffers and messaging bindings, the Go toolchain, and `flatc` when the
project has schemas. It compiles schemas into a temporary directory and does
not modify project files. It uses `flatc` from PATH or the project's
`$(BIN_DIR)/flatc` cache; `make bindings` can install the pinned compiler on
supported Linux x86-64 systems. Run `connectc generate` or `make bindings` to
generate both kinds of bindings.

## Add a daemon

From an initialized project, scaffold another signal-aware daemon:

```sh
connectc add daemon operator
```

This creates `operatord/main.go`; the trailing `d` is added automatically
unless the name already ends in `d`. The command also accepts `--dir PATH` to
target a project directory other than the current one. Daemons are discovered
automatically by the generated Makefile, so `make` builds the new executable.
The command refuses invalid names, non-Go project directories, and existing
daemon directories rather than overwriting files.

Run `make validate` after adding daemons or changing project configuration
to catch configuration, binding, and toolchain issues before building.

### Dining Philosophers template

The `dining` template creates `schema/forks.fbs` for typed acquire/release
requests and `schema/table_status.fbs` for the current fork ownership snapshot.
From the generated project directory, run these in separate terminals, in
order:

```sh
connectd --config project.toml
./bin/waiterd
./bin/philosopherd 1
./bin/philosopherd 2
./bin/philosopherd 3
```

The daemons read their endpoints from `project.toml`. Philosophers connect to
`socket`, and the waiter listens on the path under `[services].waiter`.
Run `./bin/philosopherd watch` in another terminal to follow fork ownership.
Restart the broker while the waiter and watcher are running. The watcher
marks the old value stale and receives a fresh snapshot after reconnecting.
A philosopher with an interrupted command can be restarted once the table
state has been checked.

Each philosopher thinks, asks the waiter for its two neighboring forks
through `connectd`, eats when granted, and returns the forks. The waiter grants
both forks atomically, which avoids deadlock from each philosopher holding one
fork. A busy reply means neither fork was granted, so the philosopher pauses
and asks again. The demo does not guarantee fairness. If a philosopher is
killed while holding forks or a grant reply is lost, stop the demo processes
and restart the waiter to reset the table.

Each template includes a README with its exact run commands. Add more daemons
in direct child directories ending in `d`, each with a `main.go` entry point.
Use `make build BIN_DIR=/path/to/output` to choose a different output
directory.

See the [systemd walkthrough](systemd.md) to run the scaffold as services.

## Project payload schemas

From a project directory, run `connectc makefile > Makefile` to create a
Makefile for its payload schemas. Put `.fbs` files under `schema/` and run
`make bindings` there. One `connectc generate` pipeline
parses each schema with `flatc` reflection metadata, generates the FlatBuffers
Go bindings and typed messaging helpers, and writes them under `gen/` and
daemon directories. Schemas without `connect_*` metadata generate FlatBuffers
bindings only.
For this repository, use `make -C examples/b bindings`. The generated Makefile
uses `flatc` from PATH or an explicit `FLATC=/absolute/path/to/flatc`. On
Linux x86-64 it can download and verify the pinned GitHub release, then cache
it in the project's `bin/` directory.

The robot examples define their contracts under each project's
`schema/` directory. For example, B's `acceleration.fbs` describes replaceable
accelerometer telemetry, while A and C each define the matching typed safety
status contract. The broker forwards payload bytes and their type identifiers;
the generated helpers encode and decode them for each consumer.

## Typed messaging generation

Add a `connect_name` and either `connect_call` or `connect_topic` attribute
to a namespaced FlatBuffers root table. For example, the Wi-Fi schema declares
`connect_name: "WifiStatus", connect_call: "wifi.status"`. The motion schema
uses `connect_topic: "motion.acceleration"`. After building `connectc`, run:

```sh
make -C examples/a bindings CONNECTC=../../bin/connectc
make -C examples/b bindings CONNECTC=../../bin/connectc
make -C examples/c bindings CONNECTC=../../bin/connectc
make -C examples/d bindings CONNECTC=../../bin/connectc
```

The generator finds schemas in `schema/`, resolves their generated Go packages
under `gen/` using the nearest `go.mod`, and writes bindings beside each direct
child daemon directory ending in `d` that has a `main.go`. It adds a handler
adapter in the matching provider directory, such as `wifid/` for the `wifi`
service. A generated `<Name>Operation` takes a typed implementation. Pass
those registrations to `amarconnect.ServiceHandler` and serve the result
with `ServeUnix` or `ServeUnixConfigured`. The scaffold uses
`amarconnect.RunCommand` for logging and signal cancellation.
Calls have a typed reply. Add `connect_request: "GreetingRequest"` to the
reply table to require a typed request from the same generated Go package.
FlatBuffers allows one file identifier per schema file. To keep request and
reply tables in the same file, use the reply as the root and set
`connect_request_id` to the request's four-character identifier. Without
`connect_request`, callers send an empty request body. Topics have one payload
type and generate publish, subscribe, and latest-value helpers.

`connectc generate` creates both FlatBuffers and messaging bindings from the
schema files; it no longer requires a separate `flatc` generation step. Use
`--config path/to/project.toml` to select a config and project directory. An
explicit `[[codegen.targets]]` list replaces messaging-binding discovery. For
example, to generate only a safety-status client in `operatord/`, include:

```toml
[[codegen.targets]]
directory = "operatord"
package = "main"

[[codegen.targets.bindings]]
name = "SafetyStatus"
import = "github.com/amar-jay/amarconnect/examples/a/gen/safety"
type = "Status"
service = "safety"
operation = "status"
```

A target can set `request_type` for a typed request, `handler = true` on a call binding or replace `service` and
`operation` with `topic` for a topic binding.

Add `connect_state: "topic.name"` to a reply table to generate typed
publish, latest-value, and watch helpers for that same payload. A target
override can set `state_topic`. Daemons supply their snapshot and display
callbacks. The generated helpers handle payload encoding and decoding.

## CLI output

`connectc` prints an `OK` summary when scaffolding, generating, validating, or
creating certificates succeeds. Warnings and errors go to stderr through
`log/slog`, without timestamps. Multi-line validation errors retain their list
format. Failed commands return a nonzero exit status.

Colors are enabled separately for stdout and stderr when each is a terminal.
Pipes and redirected files receive plain text. Set `NO_COLOR=1`, use a dumb
terminal to disable colors:

```sh
NO_COLOR=1 connectc validate
NO_COLOR=1 connectc units
connectc makefile > Makefile
```

`connectc makefile` writes only the Makefile to stdout so it can be redirected
directly. Commands remain noninteractive for use in Makefiles and CI.
