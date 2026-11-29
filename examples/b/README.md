# Device B

B runs wifid and motiond. Its broker exposes Wi-Fi status and the latest
motion sample to device A. See the [two-project walkthrough](../README.md).

## Broker restart

Wifid uses `amarconnect.PublishState` to refresh the local `wifi.state` topic
after the broker reconnects. From the repository root, use:

```sh
go run ./examples/b/wifid enable
go run ./examples/b/wifid status
go run ./examples/b/wifid latest
```

Leave wifid running and restart B's broker. `status` queries the provider's
current state. `latest` reads the broker's cache and returns `enabled` once
the publisher reconnects. The one-minute periodic refresh is a fallback.
Use `wifid serve --broker PATH` when running B on a custom broker socket.
