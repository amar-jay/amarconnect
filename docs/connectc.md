# connectc

`connectc` scaffolds Amarconnect projects, generates their bindings and
systemd units, and creates peer certificates. Run `connectc help COMMAND` for
flags.

| Command | Purpose | Details |
|---|---|---|
| `init` | Create a project from a template | [Start a project](examples.md#start-a-project) |
| `add daemon` | Add a daemon starter to a project | [Add a daemon](examples.md#add-a-daemon) |
| `generate` | Generate FlatBuffers and typed messaging bindings | [Typed messaging generation](examples.md#typed-messaging-generation) |
| `validate` | Check configuration, generated files, and tools | [Generate and install](systemd.md#generate-and-install) |
| `units` | Generate systemd units and an install script | [Run a project under systemd](systemd.md) |
| `certs` | Create peer certificates or a persistent CA | [Create a peer certificate bundle](network.md#create-a-peer-certificate-bundle) |
| `makefile` | Print the project Makefile | [Project payload schemas](examples.md#project-payload-schemas) |

## Output

`connectc` prints an `OK` summary when scaffolding, generating, validating, or
creating certificates succeeds. Warnings and errors go to stderr through
`log/slog`, without timestamps. Multi-line validation errors retain their list
format. Failed commands return a nonzero exit status.

Colors are enabled separately for stdout and stderr when each is a terminal.
Pipes and redirected files receive plain text. Set `NO_COLOR=1` or
`TERM=dumb` to disable colors on a terminal:

```sh
NO_COLOR=1 connectc validate
connectc makefile > Makefile
```

`connectc makefile` writes only the Makefile to stdout so it can be redirected
directly. Commands remain noninteractive for use in Makefiles and CI.
