# Minimal daemon project

This starter contains one signal-aware daemon and the standard project
configuration and Makefile. Run `make` to build it, then start `connectd` and
the daemon in separate terminals:

```sh
connectd --config project.toml
./bin/hellod
```

Add schemas under `schema/` and service daemons in direct child directories
ending in `d`. Then use `make bindings` to generate typed messaging helpers.
