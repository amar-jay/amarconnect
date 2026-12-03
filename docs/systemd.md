# Run a project under systemd

`connectc units` generates systemd units for `connectd` and for the project's
daemons, plus an install script. systemd supervises each service on its own,
so a daemon keeps running while the broker restarts. A crashed service gets a
fresh socket directory when it restarts.

## Declare the services

Add a `[systemd]` table to `project.toml` and one `[systemd.units.<daemon>]`
table for each daemon that should run as a service. Daemons without a table
get no unit, so command-line tools such as `philosopherd` stay out of it.

```toml
[systemd]
prefix = "/opt/amarconnect"            # default; binaries go in prefix/bin
connectd = "/usr/local/bin/connectd"   # default; use connectd-full for QUIC or Tailcat

[systemd.units.waiterd]                # defaults are enough for this daemon

[systemd.units.wifid]
args = ["serve"]
capabilities = ["CAP_NET_ADMIN"]       # change Wi-Fi settings without root

[systemd.units.gpsd]
groups = ["dialout"]                   # read the serial GPS receiver
```

Each unit accepts these settings:

| Setting | Default | Effect |
|---|---|---|
| `args` | none | Arguments after the binary, such as a `serve` subcommand. |
| `services` | `<daemon minus d>` if listed in `[services]` | Services whose sockets this daemon creates. |
| `user` | `amarconnect` | Account the daemon runs as. `install.sh` creates it if missing. |
| `groups` | none | Extra groups for device access, such as `dialout`, `video`, `i2c`, or `gpio`. |
| `capabilities` | none | Linux capabilities granted to a non-root user, such as `CAP_NET_ADMIN`. |
| `root` | `false` | Run as root. With `capabilities`, root is limited to those capabilities. |
| `writable_paths` | none | Paths the daemon can write despite the read-only system view. |
| `restart` | `on-failure` | systemd `Restart=` policy. |

Every service in `[services]` must belong to exactly one unit, because the
broker can only reach sockets that a unit creates.

## Privileges without sudo

A daemon never needs `sudo`. Grant the narrowest privilege that works:

1. **Device access:** add the device's group, for example `dialout` for serial
   ports or `video` for cameras.
2. **A specific kernel privilege:** add the capability. The unit grants it to
   the unprivileged user and drops every other capability.
3. **Root:** set `root = true` only when the first two are not enough, such as
   for a tool that refuses to run as anyone else. Add `capabilities` to limit
   what root can do. `connectc` warns about root units and `CAP_SYS_ADMIN`.

Every unit also gets hardening that robot services rarely need to relax: a
read-only system, no access to home directories, a private `/tmp`, no
privilege escalation, and protected kernel modules, logs, and control groups.
It leaves device files, `/sys`, realtime scheduling, the clock, and socket
families alone. Use `writable_paths` when a daemon must write, for example,
`/etc/wpa_supplicant`.

## Sockets on the device

Because each unit has a private `/tmp`, sockets live in runtime directories
under `/run` on the device. `connectc units` writes a deployment copy of
`project.toml` with the socket paths moved there. Your own `project.toml`
keeps its development paths. On the device:

| Socket | Path |
|---|---|
| Broker | `/run/amarconnect-connectd/connectd.sock` |
| Local-only broker | `/run/amarconnect-connectd/local.sock` |
| Service `waiter` from `waiterd` | `/run/amarconnect-waiterd/waiter.sock` |

All units share the `amarconnect` group, and the runtime directories are
group-accessible, so services and the broker can reach each other.

## Generate and install

From the project directory:

```sh
connectc units      # or: make units
make validate
sudo -v && make install
```

`make install` builds as you, then runs `deploy/systemd/install.sh` with
`sudo`. The script creates the `amarconnect` group and any missing service
users, checks that the requested device groups exist, and installs the
binaries, the deployment `project.toml`, and the units. It then reloads
systemd. It does not install `connectd` itself; put that binary at the
configured `connectd` path. It also does not copy network credentials. Use
absolute paths for them on the device, or install them under the prefix.
`connectc units` warns about relative credential paths.

Start the services:

```sh
sudo systemctl enable --now connectd.service waiterd.service
```

Commit `deploy/systemd/` with the project. `make validate` reports units that
are missing, edited by hand, or left over from a removed daemon, and
`connectc units` regenerates or removes them.

## Try it with the Dining Philosophers

Scaffold the [Dining Philosophers project](examples.md#start-a-project), then
append this to its `project.toml`:

```toml
[systemd]

[systemd.units.waiterd]
```

Build and install as above. As the service user, run the watcher and a
philosopher against the deployed configuration:

```sh
cd /opt/amarconnect
sudo -u amarconnect ./bin/philosopherd watch
# In another terminal, from the same directory
sudo -u amarconnect ./bin/philosopherd 1
```

`philosopherd` is not installed by default because it has no unit. Copy it to
`/opt/amarconnect/bin/` to try this.

Use `sudo systemctl restart connectd` to exercise state recovery. The watcher
reports the old sample as stale, then resyncs after the waiter republishes.
Check `journalctl -u connectd -u waiterd` for startup and listener failures.
An offline provider returns `Unavailable` and reports its configured service
as offline. A denied remote read returns `PermissionDenied`.
