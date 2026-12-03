# Project intent

Amarconnect is a Go library and a template for robotics projects built around
independent Linux services. Each device must remain useful on its own, including
when peer devices or the network are unavailable.

Services manage capabilities such as GPS, motion sensors, Wi-Fi, and cameras.
They exchange information through a shared local `connectd`. Local communication
uses FlatBuffers over Unix sockets. The intended remote transport connects devices'
`connectd` instances over authenticated, encrypted TCP connections. A gateway
enforces which information each peer is authorized to receive. Local operations
must not depend on a working remote connection.

The daemon supports local request/reply and pub/sub over Unix sockets. Remote transport
and gateway authorization currently support explicitly authorized peer reads. Implement features
incrementally when requested.

# Future hypotheses

Tailscale/tailcat is a possible direction for IoT-style device connectivity.
QUIC is a possible future transport for high-throughput data such as video.
Neither is a selected dependency or an implementation requirement. Do not add
integrations, transport abstractions, or dependencies for these ideas unless
requested. Keep the current scope focused on local messaging and the incremental
service communication work.

References to revisit when evaluating media transport:

- [IETF Media over QUIC (MoQ) documents](https://datatracker.ietf.org/wg/moq/documents/).
- [RTP over QUIC (RoQ) draft](https://datatracker.ietf.org/doc/draft-ietf-avtcore-rtp-over-quic/).

These are research references, not adopted protocols. Recheck their status when
evaluating them; do not assume a linked draft is a finalized standard.

# Communication semantics

- Current communication work is limited to local request/reply and pub/sub.
  Read `docs/zguide.md` for Guide references and the rationale for local semantics.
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
  daemon setup. Shared request routing and topic subscriptions live in
  `internal/messaging`. Do not create `internal/<name>` just to wrap a binary.
- Use `github.com/urfave/cli/v3` for CLI handling across executables. Shared
  process lifecycle code lives in `internal/cliapp`.
- Use `log/slog` for application logs, writing to stderr. Keep command output
  on stdout.
- Daemons use the standard text handler through `cliapp.Run` for
  systemd-journald capture. The handler does not map attributes or severity to
  native journal fields.
- `connectc` is an interactive tool. It uses a console handler in
  `cmd/connectc/output.go` through `cliapp.RunWithLogger`: no timestamps,
  colors only on terminals, and none with `NO_COLOR` or `TERM=dumb`. Report
  success with `success()` on stdout and warnings with `slog.Warn`. Do not
  switch daemons to this handler.
- Define wire messages in `api/message.fbs`. Run `make schema` with `flatc`
  to regenerate the Go bindings. Keep generated bindings in the repository.
- Keep reusable public library APIs outside `internal/`.
- Preserve graceful signal handling and Unix socket cleanup.
- Do not add tests unless the user asks for them. Use build, vet, and small
  manual checks appropriate to the change.
- Keep the README focused on the project overview. Put example walkthroughs
  and detailed design notes in `docs/`.
- See `docs/transport.md` for the Unix socket and FlatBuffers protocol.

# Development

- `make build`: build executables into `bin/`.
- `make vet`: run Go static checks.
- `make schema` regenerates FlatBuffers bindings and requires `flatc`.
- `make fmt`: format Go packages.

The default Snap Go launcher may fail in this environment. If needed, use the
installed toolchain directly with `make build GO=/snap/go/current/bin/go`.
