# Device B

B runs wifid and motiond. Its broker exposes Wi-Fi status and the latest
motion sample to device A over TCP/TLS, and it can serve D over QUIC using
`connectd-full`. See the [two-project walkthrough](../README.md).

## Broker restart

Wifid uses `amarconnect.MaintainState` to refresh the local `wifi.state` topic
after the broker reconnects. From the repository root, use:

```sh
go -C examples/b run ./wifid enable
go -C examples/b run ./wifid status
go -C examples/b run ./wifid latest
```

Leave wifid running and restart B's broker. `status` queries the provider's
current state. `latest` reads the broker's cache and returns `enabled` once
the publisher reconnects. The one-minute periodic refresh is a fallback.
Set `socket` and `[services].wifi` in `project.toml` to change the broker
and Wi-Fi service endpoints.

Run `go -C examples/b run ./wifid watch` to see the snapshot timestamp and
freshness. Leave it running while you restart the broker or wifid.
A disconnect or expired value is marked stale, and the first value in the
new session is marked as a resync. Use `--max-age 2s` to demonstrate expiry
without waiting for the default threshold.
