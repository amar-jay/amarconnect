# Dining Philosophers

This starter demonstrates typed request/reply and recoverable state. Three
philosophers request both neighboring forks atomically from `waiterd`, then
release them after eating. `philosopherd watch` follows fork ownership.

Generate bindings and build:

```sh
make bindings
go mod tidy
make validate
make
```

Start `connectd --config project.toml`, `./bin/waiterd`, then three separate
processes with `./bin/philosopherd 1`, `./bin/philosopherd 2`, and
`./bin/philosopherd 3`. The demo avoids deadlock by granting both forks in one
operation; it does not guarantee fairness or recover ownership if a philosopher
is killed while eating.
