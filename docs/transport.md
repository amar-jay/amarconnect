# Local transport

Amarconnect uses Go's `net` package for Unix stream sockets and FlatBuffers
for serialization. The [schema](../api/message.fbs) defines the message
kinds and envelope. The in-repository clients and service providers use `internal/transport`.

Each frame starts with a four-byte unsigned big-endian body length, followed
by a FlatBuffers message with the `AMRC` file identifier. The maximum frame
body is 4 MiB. Each connection carries one request. A subscription keeps its
connection open and receives one reply frame per available update. Replies may
carry an error string. A disconnected caller cancels forwarding, but work
already performed by the target service may still have taken effect.

Calls route by service name to configured local provider sockets. Providers
receive a `Handle` frame with the operation and payload. Each provider defines
its own payload format. Topic subscribers receive the latest available value
and subsequent updates with bounded buffering. Clients can query the latest
value separately.

Run `make schema` after changing the schema. The checked-in Go bindings were
generated with flatc 23.5.26. On Linux x86-64, if flatc is missing, `make schema` downloads
the pinned [FlatBuffers release](https://github.com/google/flatbuffers/releases/tag/v23.5.26),
verifies its SHA-256 checksum, and installs the compiler into `bin/`.
The download uses `curl`, `unzip`, and `sha256sum`. Use
`make schema FLATC=/path/to/flatc` to select a compiler.
Normal builds use the generated bindings directly.

Keep existing field positions and enum values stable within the current
FlatBuffers protocol. Add optional fields at the end of the table and choose
defaults that older senders can omit. For example, a command error from an
older broker omits `call_outcome` and decodes as `Unknown`. Use a new
protocol version for incompatible changes.

## Deadlines and slow subscribers

Unary exchanges have a six-second ceiling, shortened by the caller's context
deadline. The request carries that deadline to its handler. The broker gives
forwarded calls at most five seconds and cancels forwarding when the caller
disconnects. A timed-out command can still have taken effect.

A subscription can remain idle. Each subscriber has one pending update slot
and a newer publication replaces any queued update. Socket buffers can still
hold previously sent frames. If a frame write stalls for five seconds, the
server closes the subscriber's connection and frees its slot. The broker
accepts up to 128 persistent Unix streams across subscriptions and readiness
watches. This leaves inbound capacity for short requests. Valid stream
requests release their receive-frame reservation before persistent serving.
On reconnect, a subscriber receives the latest retained value if one exists.

## Errors and restart recovery

Failure replies include an `ErrorCode` and a diagnostic string. Use the code
for decisions. Invalid input, missing routes or values, capacity limits,
unsupported operations, peer unavailability, deadlines, cancellation, and
internal failures have distinct codes. Generated calls use `ExchangeCall` to
report delivery through `CallOutcomeOf(err)`. `NotDispatched` means the call
was rejected or failed before sending to its provider. `Replied` means a
provider reply arrived, including a typed rejection. `Unknown` means the
caller lacks a definitive reply and should reconcile the outcome before
issuing a command again. Older brokers may return `Unknown` for failures
where a newer broker can report a more precise outcome.

The motion watcher reconnects after a connection loss with backoff from 100 ms
to two seconds. A delivered sample resets that backoff. The publisher discards
samples it cannot deliver during an outage and sends fresh samples when the
broker returns. Its subscription receives any retained value on reconnect.

The broker's topic cache is in memory and is empty after restart. The Wi-Fi
provider owns its current state and can answer a fresh `status` request even
after the broker restarts. The example retries unavailable status reads within
its three-second deadline. It sends `enable` and `disable` commands once.

## Pub/sub bandwidth

The broker meters publication ingress and subscription output in framed bytes,
including the four-byte length header. Defaults are 4 MiB/s ingress, 4 MiB/s
aggregate fan-out, and 1 MiB/s per subscriber. Each budget can burst by 128 KiB.
Set `publish_rate`, `fanout_rate`, `subscriber_rate`, and `burst` under
`[pubsub]` in the [TOML config](../examples/b/project.toml). Rates are positive bytes per second. The common burst must be
at least 67,584 bytes so a maximum-size publication reply can fit.

Ingress frames that exceed the available budget receive `RateLimited` before
they change retained state. The broker has already read the incoming frame at
that point. Each subscriber's copy counts against both output budgets,
including its initial snapshot. While waiting, newer values replace the queued
value. The socket write deadline starts when the broker attempts the write.
Request/reply and latest-value queries use their own deadlines and do not draw
from these budgets.

Start the daemon with `connectd --config path/to/project.toml`. Omitted
settings use the built-in defaults shown in the example, except service
routes, which default to empty. Starting without `--config` uses those
defaults. Unknown keys and invalid settings fail before the socket is opened.

## Payload types

Every nonempty payload must declare a four-byte FlatBuffers file identifier
in `payload_type`, and it must match the payload's file identifier. Empty
requests and acknowledgements carry neither. The transport checks this on
read and write. Services use bindings generated from the same schema and
check the expected type before decoding. The identifier check alone does
not validate the entire application payload. Clients sending older untyped
payloads need to upgrade with the daemon.

### Service-owned state

Services can run `amarconnect.MaintainState` with a snapshot callback, a
refresh interval, and an optional channel of change notifications. The helper
publishes typed snapshots at startup and refreshes the topic even when the
state is unchanged. If the broker restarts, the next successful refresh
restores the retained topic value. Subscribers may receive duplicate
snapshots. Services can also expose a request/reply operation for the
authoritative current state.

Until the owner can publish again, a restarted broker has no value for that
topic. The helper adds no persistence.

### Broker readiness

`amarconnect.WatchBroker` opens a local readiness session. It reports ready
after the broker acknowledges the watch, and reports disconnected on loss of
the session. Heartbeats every two seconds keep idle sessions alive. Six
seconds without a complete frame triggers reconnect with bounded backoff.
Cancel the context to stop the watch. Readiness describes the broker socket.
A call to an unknown service returns `NotFound`. A configured provider that
cannot be reached returns `Unavailable`. Commands are sent once per call.

`MaintainState` also listens for readiness. It republishes on a new broker
session, so the refresh interval does not determine restart recovery time.
Periodic refresh still covers transient publication failures and older brokers.

### State snapshots

`MaintainState` sends a complete snapshot. The broker timestamps it and keeps
the latest value. Use one authoritative publisher per state topic.

`WatchState` registers the subscription and captures the retained value
atomically. Later snapshots replace the current value. The broker may
coalesce updates under backpressure. The watcher marks the current value
stale on disconnect or after its maximum age. The first snapshot after
reconnect or expiry is marked as a resync. A fresh snapshot after a
provider restart can be applied directly.

Choose a maximum age longer than the publication refresh interval if
unchanged state should remain fresh. Ordinary motion publications keep
their existing latest-value behavior.
