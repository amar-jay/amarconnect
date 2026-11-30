# Device D · QUIC monitor

D runs `quicmonitord`, an independent client that reads B's Wi-Fi status and latest
motion sample through its local broker. D's peer configuration points TCP at an
unused port and configures B's QUIC listener, so a successful read demonstrates
the TCP-to-QUIC fallback with the same mutual-TLS peer identity and read
permissions.

## Run D with B locally

Generate one certificate bundle containing both device identities. If you also
run A, include its identity in the same command:

```sh
make build
make connectd-full
./bin/connectc certs --out examples/tls \
  device-a.amarconnect.test \
  device-b.amarconnect.test \
  device-d.amarconnect.test
make -C examples/d build
```

B's checked-in `project.toml` enables a QUIC listener on
`127.0.0.1:17464` and grants D permission to read `wifi/status` and
`motion.acceleration`. D's [`project.toml`](project.toml) uses that QUIC
endpoint and points its TCP attempt at unused port `17463`. Both brokers need
the full build for QUIC:

```sh
# Terminal 1: repository root
./bin/connectd-full --config examples/b/project.toml

# Terminal 2: repository root
./bin/connectd-full --config examples/d/project.toml

# Terminals 3 and 4: repository root
go -C examples/b run ./wifid serve
go -C examples/b run ./motiond publish
```

In another terminal, enable Wi-Fi and ask D to read B:

```sh
go -C examples/b run ./wifid enable
go -C examples/d run ./quicmonitord status
```

The result includes B's Wi-Fi state and latest motion sample. If B's QUIC
listener is unavailable, the read fails; Amarconnect does not retry the
request over a different path after the request has been sent.

For the network-wide Docker scenario, including A over TCP/TLS and C over
Tailcat, run the [integration smoke test](../README.md#run-the-smoke-test-in-docker).
