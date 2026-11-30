# Stateful service project

This starter demonstrates a changing state value served through a typed call
and published as a recoverable snapshot. `counterd` owns and publishes the
counter state. `watchd latest` reads the retained snapshot; `watchd watch`
follows updates and reports stale/resync notifications.

Generate bindings and build:

```sh
make bindings
go mod tidy
make validate
make
```

Start `connectd --config project.toml`, then run `./bin/counterd serve` and
`./bin/watchd watch` in separate terminals. Restarting the broker causes the
watcher to reconnect and retrieve the latest state.
