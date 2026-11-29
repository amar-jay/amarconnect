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
generated with flatc 23.5.26. Use `make schema FLATC=/path/to/flatc` to select
a compiler. Normal builds use the generated bindings directly.

The gRPC and FlatBuffers wire formats are incompatible. Upgrade the daemon,
clients, and service providers together.
