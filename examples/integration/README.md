# Integration tests

Run the four-device application flow with:

```sh
sh examples/integration/full-system.sh
```

Run both isolated B/C/D network scenarios with:

```sh
sh examples/integration/network-suite.sh
```

The network suite invokes `network-scenario.sh direct` for routed mTLS TCP/TLS
and `network-scenario.sh derp` for three-relay fallback and failover. Run one
scenario directly by passing either argument to that script.
