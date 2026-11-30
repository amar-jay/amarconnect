# Device C · Tailcat monitor

C runs `monitord`, an independent daemon that polls device B's Wi-Fi status
and latest motion sample through its local broker. A still runs `hellod` and
reads the same device over TCP/TLS. B runs `wifid` and `motiond` and serves both
peers from one broker.

Run the [container smoke test](../README.md#run-the-smoke-test-in-docker)
from the repository root:

```sh
sh examples/smoke-test.sh
```

The test starts all three devices in separate containers and provisions
temporary mTLS and Tailcat credentials. It prints `A over TCP/TLS` and
`C over Tailcat` results with enabled Wi-Fi and a motion sample. A local
DERP relay lets the test run on private Docker networks.

The [C config](project.toml) points TCP and QUIC at unused loopback ports
inside C's container to exercise both fallback steps. The
[B receiver template](receiver.toml.in) allows A and C to read `wifi/status`
and `motion.acceleration`. The runner renders B's TCP listener and C's
generated node key into B's config.

## Build and run the monitor separately

```sh
make -C examples/c build
```

The checked-in [project.toml](project.toml) is C's broker configuration.
Provision C's mTLS files under `examples/tls/` and its Tailcat identity and
B's private address file under `examples/c/secrets/`, or edit the paths in
the config. With C's full broker running, start the monitor from `examples/c`.
Use `./bin/monitord status` for one JSON sample or `./bin/monitord watch`
for continuous polling. The watch keeps polling after
temporary read errors. C owns its Go module, schemas, and generated bindings.

Tailcat may use a direct path or DERP inside the Docker network. To observe
NAT hole punching, use separate devices behind NATs. See the
[network guide](../../docs/network.md) for persistent credential setup.
