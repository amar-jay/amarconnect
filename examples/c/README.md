# Device C · Tailcat monitor

C runs `monitord`, an independent daemon that polls device B's Wi-Fi status
and latest motion sample through its local broker. A still runs `hellod` and
reads the same device over TCP/TLS. B runs `wifid` and `motiond` and serves both
peers from one broker.

From the repository root, run:

```sh
sh examples/c/smoke-test.sh
```

You need Go 1.27.4 or later, Make, OpenSSL, and access to the Tailcat DERP
service. The demo uses the pinned Tailcat Go library to provision its keys.
The full broker embeds Tailcat for the peer connection. Set `GO` to override
the Go executable.

The script builds the brokers and daemons, provisions temporary mTLS and
Tailcat keys, and enables Wi-Fi on B. It prints one status from A over
TCP/TLS and one from C's running monitor over Tailcat. Each includes
`"wifi_enabled":true` and an `acceleration_z` value. The script stops the
processes and deletes the temporary credentials on exit.

The [C config](project.toml) points TCP and QUIC at unused loopback
ports to exercise both fallback steps. The [B config](receiver.toml.in)
listens on TCP for A and through embedded Tailcat for C. Both peers can read
`wifi/status` and `motion.acceleration`. Leave TCP ports 17463 and 17465 and
UDP port 17464 free while running the demo.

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

On this loopback setup Tailcat may use a direct connection or DERP. To
observe hole punching, use separate devices behind NATs. See the
[network guide](../../docs/network.md) for persistent credential setup.
