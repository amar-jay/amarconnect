# Device B · base platform

B hosts simulated Wi-Fi and accelerometer capabilities. `wifid` serves a
current status call and maintains recoverable `wifi.state`; `motiond` publishes
replaceable `motion.acceleration` samples. D and C consume these capabilities
through their own local brokers, with peer access controlled by B's policy.

## Wi-Fi state recovery

`wifid` uses `amarconnect.MaintainState` to refresh its local state topic after
the broker reconnects. From the repository root:

```sh
go -C examples/b run ./wifid enable
go -C examples/b run ./wifid status
go -C examples/b run ./wifid latest
```

`status` queries the provider's current state. `latest` reads the broker's
cached state, which is refreshed when the publisher reconnects. Use
`go -C examples/b run ./wifid watch` to see the snapshot timestamp and
freshness; a resync is marked after reconnecting.

Inspect the latest accelerometer sample locally with:

```sh
go -C examples/b run ./motiond latest
```

The checked-in configuration is a demonstration template. For the complete
four-device network setup and an outage check proving B's local services remain
available, run the [Docker smoke test](../README.md#run-the-complete-scenario).
