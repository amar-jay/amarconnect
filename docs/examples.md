# Local messaging examples

## Hello

Run these in separate terminals from the repository root:

```sh
go run ./example/hello serve
make build && ./bin/connectd --service hello=/tmp/amarconnect-hello.sock
go run ./example/hello demo
```

The demo prints a forwarded greeting, an initial topic snapshot, a live update,
and the current value from a separate query. Each `--service NAME=/absolute/socket`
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
./bin/connectd --service wifi=/tmp/amarconnect-wifi.sock
```

Run the motion publisher and watcher in separate terminals:

```sh
go run ./example/motion publish
go run ./example/motion watch
```

The publisher simulates a stationary accelerometer at 5 Hz, with about
9.81 m/s² on the vertical axis and random noise on all three axes. Each JSON
sample has a timestamp so consumers can check its age.

Run `go run ./example/wifi serve` in another terminal. Then send a command and
query the provider's current state through `connectd`:

```sh
go run ./example/wifi enable
go run ./example/wifi status
go run ./example/wifi disable
```

The Wi-Fi provider starts disabled and stores simulated state in memory. Each
command replies with the resulting state. The status query works even when the
state has not changed since the last command.
