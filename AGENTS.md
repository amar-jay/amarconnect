# Project intent

Amarconnect is a Go library and a template for robotics projects built around
independent Linux services. Each device must remain useful on its own, including
when peer devices or the network are unavailable.

Services manage capabilities such as GPS, motion sensors, Wi-Fi, and cameras.
They exchange information through a shared local `connectd`. Local communication
uses gRPC over Unix sockets. The intended remote transport connects devices'
`connectd` instances over authenticated, encrypted TCP connections. A gateway
enforces which information each peer is authorized to receive. Local operations
must not depend on a working remote connection.

Remote transport, gateway authorization, and the communication patterns below
are architectural goals, not currently implemented features. The current daemon
only serves a minimal local gRPC Hello RPC. Implement features incrementally
when requested; do not build the entire architecture ahead of need.

# Future hypotheses

Tailscale/tailcat is a possible direction for IoT-style device connectivity.
QUIC is a possible future transport for high-throughput data such as video.
Neither is a selected dependency or an implementation requirement. Do not add
integrations, transport abstractions, or dependencies for these ideas unless
requested. Keep the current scope focused on local gRPC and the incremental
service communication work.

References to revisit when evaluating media transport:

- [IETF Media over QUIC (MoQ) documents](https://datatracker.ietf.org/wg/moq/documents/).
- [RTP over QUIC (RoQ) draft](https://datatracker.ietf.org/doc/draft-ietf-avtcore-rtp-over-quic/).

These are research references, not adopted protocols. Recheck their status when
evaluating them; do not assume a linked draft is a finalized standard.

# Communication semantics

- Current communication work is limited to local request/reply and pub/sub.
  Read `docs/zguide.md` for Guide references and proposed local semantics;
  the notes do not imply that routing or subscriptions are already implemented.
- Use the communication pattern appropriate to the information, including
  request/reply and publish/subscribe. The ZeroMQ Guide can inspire design;
  do not introduce a ZeroMQ library or dependency.
- Transient telemetry, such as motion readings, may tolerate dropped samples
  when a newer sample supersedes the missed one.
- State updates, such as Wi-Fi status, must have a way to retrieve current
  state after missed updates, even if there are no subsequent changes.
- Commands need replies describing their outcomes. A timeout or missing reply
  means the outcome is unknown; it does not establish that execution failed.
  Do not blindly retry commands with side effects or assume exactly-once
  execution.
- Remote sharing must respect peer authorization and must not prevent local
  services from operating during network outages.
- High-throughput data transport, including video, is out of scope for now.

# Implementation guidance

- Keep changes minimal. Avoid speculative abstractions, additional layers, or
  packages until a concrete need exists.
- Keep executable-specific code in `cmd/<name>/`, including CLI definitions and
  server implementation. Do not create `internal/<name>` just to wrap a binary.
- Use `github.com/urfave/cli/v3` for CLI handling across executables. Shared
  process lifecycle code lives in `internal/cliapp`.
- Use `log/slog` for application logs, writing to stderr for systemd-journald
  capture. Keep command output on stdout. The current text handler does not map
  attributes or severity to native journal fields.
- Define gRPC contracts in `api/<service>/v1/`. Regenerate Go bindings with
  `make proto`; do not edit generated files by hand. Keep generated bindings in
  the repository so ordinary builds do not need protobuf generators.
- Keep reusable public library APIs outside `internal/`.
- Preserve graceful signal handling and Unix socket cleanup.
- Do not add tests unless the user asks for them. Use build, vet, and small
  manual checks appropriate to the change.
- Keep the README accurate about what is implemented and what is planned.

# Development

- `make build`: build executables into `bin/`.
- `make vet`: run Go static checks.
- `make proto`: install pinned generators and regenerate protobuf bindings;
  requires `protoc`.
- `make fmt`: format Go packages.

The default Snap Go launcher may fail in this environment. If needed, use the
installed toolchain directly with `make build GO=/snap/go/current/bin/go`.
