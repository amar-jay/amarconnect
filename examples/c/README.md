# Device C · safety supervisor

C runs two independent services. `safetyd` polls Wi-Fi and acceleration from B
and fused orientation from D through C's local broker. It evaluates input
freshness and a demonstration tilt threshold, publishes recoverable
`safety.state`, and serves the typed `safety/status` operation. `alertd` watches
that local state and reports health transitions. A is authorized to read only
C's safety status through mutually authenticated TCP/TLS.

The safety calculation is illustrative only; its threshold is not a robotics
safety recommendation or a certified controller. A missing or stale input
degrades the reported state rather than preventing C from serving local
requests.

The [Docker smoke test](../README.md#run-the-complete-scenario) provisions
temporary credentials and runs the full topology. It exercises C's Tailcat
fallback for reads from B, its TCP/TLS read from D, local safety-state
publication and watching, and A's TCP/TLS status read. The checked-in
[`project.toml`](project.toml) and [`receiver.toml.in`](receiver.toml.in)
define the peer routes and narrow read permissions used by that setup.

For isolated network-path coverage with B, C, and D only, run
[`network-suite.sh`](../integration/network-suite.sh). It verifies routed mTLS
TCP/TLS without shared device networks, then Tailcat fallback through a
three-relay mesh with sequential relay failures.

Build C's daemons from the repository root with `make -C examples/c build`.
The generated bindings and schemas are maintained in this project's module.
