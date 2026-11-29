# Local messaging: notes from the ZeroMQ Guide

These notes use the Guide as a design reference for Amarconnect. We use Go,
gRPC, and Unix sockets; no ZeroMQ library or wire protocol is planned. The
current code only implements Hello. Everything below is guidance for incremental
work on local request/reply and publish/subscribe, not an implemented contract.

## What the Guide contributes

[Chapter 1: Basics](https://zguide.zeromq.org/docs/chapter1/) introduces
request/reply, publish/subscribe, and pipelines. Request/reply pairs a request
with a response; publish/subscribe distributes updates to interested receivers.
ZeroMQ's basic REQ/REP sockets enforce alternating send/receive operations.
That socket rule does not need to carry over to gRPC: independent RPCs can run
concurrently.

[Chapter 2: Sockets and Patterns](https://zguide.zeromq.org/docs/chapter2/)
separates communication patterns from transport and explains intermediaries,
message envelopes, and queue limits. Connecting a socket is different from
knowing that the application on the other end is ready. Buffering needs limits;
unbounded queues turn a slow receiver into a memory problem.

[Chapter 4: Reliable Request-Reply Patterns](https://zguide.zeromq.org/docs/chapter4/)
starts with failures: processes can stop, requests and replies can be lost, and
clients need a way to stop waiting. Retrying can execute a request more than
once, so idempotency matters. Its broker and service-routing examples are useful
background, without requiring their full protocols here.

[Chapter 5: Advanced Pub-Sub Patterns](https://zguide.zeromq.org/docs/chapter5/)
explains late subscribers, slow subscribers, lost updates, last-value caching,
and synchronizing state using snapshots plus updates. Basic pub/sub does not
provide a historical log or prove that subscribers processed an update. A
separate request/reply path can recover state that a subscriber missed.

## Applying this locally

The following are proposed Amarconnect choices, rather than claims that gRPC
automatically provides the Guide's semantics. Services connect to the local
`connectd` Unix socket. Conceptually, requests flow from a caller through
`connectd` to a service, with replies returning to the caller. Publications flow
from a service through `connectd` to interested subscribers. The service owns
its hardware behavior and authoritative state; `connectd` routes communication.
The registration and routing protocol still needs to be designed.

| Information | Pattern | Example | If something is missed |
| --- | --- | --- | --- |
| Query | Request/reply | Get current Wi-Fi status | Caller can issue a new query |
| Command | Request/reply | Ask a service to change configuration | Missing reply means unknown outcome |
| Transient telemetry | Pub/sub | Latest motion reading | Accept a gap and use a newer reading |
| Current state | Pub/sub plus query | Wi-Fi status changes | Query current state and resume updates |

## Request/reply

Use unary gRPC calls as the starting point. A request must identify its target
service and operation; a reply must correspond to that request. How services
register and receive forwarded calls is still open. Avoid choosing a generic
message envelope before the first concrete routing requirement.

Give requests deadlines and propagate cancellation. A successful transport
exchange is not enough to describe a command's result: distinguish acceptance
from completion when those differ. A timeout or cancellation does not roll back
work already performed. If the reply is missing, report uncertainty rather than
claiming the command failed. Queries can generally be retried; side-effecting
commands need an explicit retry policy. Add command identifiers and duplicate
handling only when a concrete operation needs safe retries; do not promise
exactly-once execution.

## Publish/subscribe

Use gRPC streams as the starting transport for subscriptions. A successful
publish call means only what its contract explicitly acknowledges; it must not
silently imply that every subscriber received or acted on the publication.
gRPC flow control does not choose application queue or overflow policies for us.

For replaceable telemetry, keep each subscriber's queue bounded and define
whether overflow drops older samples or disconnects the subscriber. A slow
subscriber must not stall unrelated subscribers or hardware sampling. Samples
should carry enough timing information for consumers to reject stale readings.

For state, expose a current-state query alongside change notifications. Simply
querying and then subscribing leaves a race where an update can be missed.
When implementing this, define a consistent handoff: for example, a watch that
starts with a snapshot and then emits ordered updates, or a snapshot revision
combined with buffered, versioned updates. The chosen contract must also handle
reconnection and service restarts. Do not build a durable replay log just to
recover the current Wi-Fi status.

## Scope and failure boundaries

Start with one device, request/reply, and pub/sub. Local clients must account
for service and `connectd` restarts; cross-service communication is unavailable
while the local daemon is down. Independence from the external network does not
make the local daemon failure-free. Services should continue whatever standalone
hardware behavior is appropriate during that interruption.

Worker pipelines, durable queues, broker failover, remote gateways, Tailscale/
tailcat, QUIC, and video transport are outside this work. They do not need APIs
or dependencies now. Next implementation choices should be driven by a concrete
local service example, with queue limits and recovery behavior stated explicitly.
