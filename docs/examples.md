# Local messaging examples

## Hello

Run these in separate terminals from the repository root:

```sh
go run ./example/hellod serve
make build && ./bin/connectd --config example/project.toml
go run ./example/hellod demo
```

The demo prints a forwarded greeting, an initial topic snapshot, a live update,
and the current value from a separate query. Each entry under `[services]` in the TOML config
maps a name to a local provider implementing the `Handle` frame. The provider
defines the operation and payload format. Calls have a five-second forwarding
limit, or a shorter caller deadline. A missing command reply leaves the outcome
unknown.

`Publish` stores the latest value in memory and offers it to subscribers.
`Subscribe` starts with the current value if present, then streams updates.
Each subscriber has one pending slot, so a newer update can replace a queued
one. `GetLatest` retrieves the current value without waiting for another update.
The broker retains up to 128 topics and accepts publications up to 64 KiB each.
Values reset on daemon restart. Place sockets in a directory accessible only to
the local services and users that should be able to call or publish.

## Motion and Wi-Fi

Start `connectd` with the Wi-Fi route configured:

```sh
make build
./bin/connectd --config example/project.toml
```

Run the motion publisher and watcher in separate terminals:

```sh
go run ./example/motiond publish
go run ./example/motiond watch
```

The publisher simulates a stationary accelerometer at 5 Hz, with about
9.81 m/s² on the vertical axis and random noise on all three axes. Each
sample has a timestamp so consumers can check its age.

Run `go run ./example/wifid serve` in another terminal. Then send a command and
query the provider's current state through `connectd`:

```sh
go run ./example/wifid enable
go run ./example/wifid status
go run ./example/wifid disable
```

The Wi-Fi provider starts disabled and stores simulated state in memory. Each
command replies with the resulting state. The status query works even when the
state has not changed since the last command.

## Project payload schemas

From a project directory, run `connectc makefile > Makefile` to create a
Makefile for its payload schemas. Put `.fbs` files under `schema/` and run
`make schema` there. The generated Go bindings and object types go under `gen/`. For this
repository, use `make -C example schema`. The generated Makefile uses
`flatc` from PATH or an explicit `FLATC=/absolute/path/to/flatc`. On Linux
x86-64 it can also download and verify the pinned GitHub release, then cache
it in the project's `bin/` directory.

The example project defines its accelerometer payload in
`example/schema/acceleration.fbs`. Motiond sends FlatBuffers payloads and
prints decoded readings as JSON in watch mode. Greetings use separate `GREQ` and `GREP` types, Wi-Fi state uses `WIFI`, and the demo topic uses `STAG`. The combined
status uses the example project's generated `DVST` type. The broker forwards
payload bytes and their type identifiers.

## Daemon-to-daemon status

Start `connectd` with `example/project.toml`, then run these in separate
terminals:

```sh
go run ./example/wifid serve
go run ./example/motiond publish
go run ./example/hellod serve
```

Run `go run ./example/hellod status` after the first motion sample arrives.
The client calls hellod through connectd. Hellod calls wifid for current Wi-Fi
state and fetches the latest FlatBuffers reading published by motiond. The
result contains both values as JSON. Run `go run ./example/wifid enable` and
repeat the status call to see the change.

Each daemon keeps its handwritten payload codecs in its own directory.
Daemons share the generated schema bindings under `example/gen/`.

The generated object API provides payload structs such as `AccelerationT`
and their `Pack` and `UnPack` methods. The motion watcher and status command
print JSON using the generated fields, including timestamps in Unix
nanoseconds. Each daemon still checks the expected payload identifier at
its decode boundary.

## Typed messaging generation

Add a `connect_name` and either `connect_call` or `connect_topic` attribute
to a namespaced FlatBuffers root table. For example, the Wi-Fi schema declares
`connect_name: "WifiStatus", connect_call: "wifi.status"`. The motion schema
uses `connect_topic: "motion.acceleration"`. After building `connectc`, run:

```sh
make -C example bindings CONNECTC=../bin/connectc
```

The generator finds schemas in `schema/`, resolves their generated Go packages
under `gen/` using the nearest `go.mod`, and writes bindings beside each direct
child daemon directory ending in `d` that has a `main.go`. It adds a handler
adapter in the matching provider directory, such as `wifid/` for the `wifi`
service. Calls have no request body and a typed reply. Topics have one payload
type and generate publish, subscribe, and latest-value helpers.

Run `connectc generate` from the project directory when FlatBuffers bindings
already exist. Use `--config path/to/project.toml` to select a config and project
directory. An explicit `[[codegen.targets]]` list replaces discovery. For
example, to generate only a Wi-Fi client in `hellod/`, include:

```toml
[[codegen.targets]]
directory = "hellod"
package = "main"

[[codegen.targets.bindings]]
name = "WifiStatus"
import = "amarconnect/example/gen/demo"
type = "WifiState"
service = "wifi"
operation = "status"
```

A target can set `handler = true` on a call binding or replace `service` and
`operation` with `topic` for a topic binding.
