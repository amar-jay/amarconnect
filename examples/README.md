# Example projects

These four consumer projects simulate a small robot fleet using independent
Linux services. Each device has its own Go module, daemons, schemas, and local
`connectd`. Services talk to their local broker over Unix sockets; device
daemons do not call each other directly. The examples use simulated inputs, so
they need no hardware.

| Device | Daemons | Role |
|---|---|---|
| [A](a/) — operator console | `operatord` | Reads the robot's safety status from C through A's broker and authenticated TCP/TLS. |
| [B](b/) — base platform | `wifid`, `motiond` | Maintains recoverable Wi-Fi state and publishes replaceable accelerometer telemetry. |
| [C](c/) — safety supervisor | `safetyd`, `alertd` | Reads B's state and telemetry plus D's fused IMU, evaluates freshness and tilt, publishes retained safety state, and serves a typed status call. |
| [D](d/) — sensor-fusion node | `gyrod`, `imud` | Combines local gyro readings with B's acceleration and serves fused orientation to C. |

### Device and service topology

```mermaid
flowchart LR
  subgraph A["Device A · operator console"]
    A_operator["operatord"]
    A_broker["connectd"]
    A_operator <-->|"Unix socket"| A_broker
  end

  subgraph B["Device B · base platform"]
    B_wifi["wifid"]
    B_motion["motiond<br/>simulated accelerometer"]
    B_broker["connectd-full"]
    B_wifi <-->|"Unix socket"| B_broker
    B_motion -->|"publish motion.acceleration"| B_broker
  end

  subgraph C["Device C · safety supervisor"]
    C_safety["safetyd"]
    C_alert["alertd"]
    C_broker["connectd-full"]
    C_safety <-->|"Unix socket"| C_broker
    C_alert <-->|"watch retained safety.state"| C_broker
  end

  subgraph D["Device D · sensor fusion"]
    D_gyro["gyrod<br/>simulated gyroscope"]
    D_imu["imud"]
    D_broker["connectd-full"]
    D_gyro -->|"publish gyro.angular_velocity"| D_broker
    D_broker -->|"local gyro subscription"| D_imu
    D_imu -->|"publish imu.orientation"| D_broker
  end

  A_broker <-->|"mTLS TCP/TLS · safety/status"| C_broker
  C_broker <-->|"Tailcat fallback · Wi-Fi and acceleration"| B_broker
  D_broker <-->|"mTLS TCP/TLS · acceleration"| B_broker
  C_broker <-->|"mTLS TCP/TLS · imu.orientation"| D_broker

  subgraph RelayMesh["DERP relay mesh"]
    R1["relayd 1"]
    R2["relayd 2"]
    R1 <-->|"mesh forwarding"| R2
  end
  B_broker -.->|"outbound Tailcat session"| R1
  C_broker -.->|"outbound Tailcat session"| R2
```

The brokers route all cross-device requests and subscriptions. B's Wi-Fi status
is state that can be queried again after missed updates; accelerometer and gyro
samples are telemetry where a newer sample supersedes an older one. D fuses B's
latest acceleration with its gyro stream and publishes orientation. C consumes
those inputs through its broker, evaluates a simple illustrative health policy,
and makes current safety state available locally and to authorized peer A.
The tilt threshold is a demonstration value, not a robotics safety
recommendation or certified safety controller.

## Run the complete scenario

The full Docker smoke test is the application-level end-to-end setup. It builds
all four projects and provisions temporary mTLS certificates, Tailcat
identities, relay maps, and two relays:

```sh
sh examples/integration/full-system.sh
```

It requires Go, Make, OpenSSL 3 or later, and a working local Docker daemon.
The test checks that A reads C over TCP/TLS; C reads B through the Tailcat
fallback and D over TCP/TLS; D fuses B's acceleration with its gyro input; and
`alertd` receives C's safety state locally. It also exercises local service
availability during a peer outage, relay authorization and recovery, map
updates, and relay failover. Temporary containers, networks, and credentials
are removed on exit. Set `GO` to select a Go executable or `DEMO_IMAGE` to use
a different container image.

## Test network paths independently

The networking suite runs two isolated B/C/D tests. Device containers each
join a distinct Docker network, so they cannot reach one another through shared
network membership:

```sh
sh examples/integration/network-suite.sh
```

The `direct` scenario places a transparent TCP-forwarding gateway between
those networks and verifies B–C, B–D, and C–D connections using the brokers'
end-to-end mTLS identities. The `derp` scenario disables C's direct routes
to B, uses three DERP relays for that peer path, then takes two relays down in
turn and verifies the safety state remains ready through the surviving relay.
The gateway forwards bytes only; TLS remains between the device brokers. Run
one with `sh examples/integration/network-scenario.sh direct` or
`sh examples/integration/network-scenario.sh derp`.

These tests use the same Go, Make, OpenSSL, and Docker requirements. Each test
creates and removes its own networks, containers, and credentials.

## Build and inspect individual projects

Each device is an independent Go module. Build `connectc`, validate each
project, and then build its daemons from the repository root:

```sh
make build
make -C examples/a validate CONNECTC=../../bin/connectc
make -C examples/b validate CONNECTC=../../bin/connectc
make -C examples/c validate CONNECTC=../../bin/connectc
make -C examples/d validate CONNECTC=../../bin/connectc
make -C examples/a build
make -C examples/b build
make -C examples/c build
make -C examples/d build
```

For validation, Go and `flatc` must be available; set `FLATC=/path/to/flatc`
if the compiler is not on `PATH`. Each project's `make bindings` target can
cache the pinned compiler under its `bin/` directory on Linux x86-64.

The checked-in project configs describe the broker endpoints and peer
permissions. They use demonstration addresses and credentials; the smoke test
renders container-specific configuration and provisions credentials rather
than relying on those local defaults. See the [A](a/README.md), [B](b/README.md),
[C](c/README.md), and [D](d/README.md) walkthroughs for each daemon's
responsibilities.

Schemas live in each project's `schema/` directory, with generated bindings
checked in. After changing a schema, regenerate its bindings from the
repository root:

```sh
make -C examples/a bindings CONNECTC=../../bin/connectc
make -C examples/b bindings CONNECTC=../../bin/connectc
make -C examples/c bindings CONNECTC=../../bin/connectc
make -C examples/d bindings CONNECTC=../../bin/connectc
```

The projects use a local Go `replace` directive to build against this
Amarconnect checkout. For a new consumer-project scaffold, see
[`docs/examples.md`](../docs/examples.md).
