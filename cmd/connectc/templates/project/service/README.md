# Typed service project

This starter demonstrates a typed request/reply service. `greetingd` serves a
greeting operation through the local broker; `greeterd say NAME` calls it.
Both processes load their broker and service endpoints from `project.toml`.

Generate bindings and build:

```sh
make bindings
go mod tidy
make validate
make
```

Start `connectd --config project.toml`, then run `./bin/greetingd serve` and
`./bin/greeterd say Ada` in separate terminals.
