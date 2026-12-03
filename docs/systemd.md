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
| `user` | `amarconnect-<daemon>` | Account the daemon runs as. `install.sh` creates it if missing. |
| `groups` | none | Extra groups for device access, such as `dialout`, `video`, `i2c`, or `gpio`. |
| `capabilities` | none | Linux capabilities granted to a non-root user, such as `CAP_NET_ADMIN`. |
| `root` | `false` | Run as root. With `capabilities`, root is limited to those capabilities. |
| `writable_paths` | none | Paths the daemon can write despite the read-only system view. |
| `restart` | `on-failure` | systemd `Restart=` policy. |

Every service in `[services]` must belong to exactly one unit, because the
broker can only reach sockets that a unit creates.

Each daemon runs as its own user by default, and `connectd` runs as
`amarconnect-connectd`. All of them share the `amarconnect` group. The group
lets services reach each other's sockets. Separate users stop one service
from stopping another or replacing its socket to intercept its calls.
`connectc` warns when two units share a `user`.

## Privileges without sudo

A daemon never needs `sudo`. Grant the narrowest privilege that works:

1. **Device access:** add the device's group, for example `dialout` for serial
   ports or `video` for cameras.
2. **A specific kernel privilege:** add the capability. The unit grants it to
   the unprivileged user and drops every other capability.
3. **Root:** set `root = true` when the first two are not enough, such as for
   a vendor tool that only runs as root. Add `capabilities` to limit what root
   can do. `connectc` warns about root units and `CAP_SYS_ADMIN`.

Some access is granted by the system rather than the unit. Put those rules in
the project and `install.sh` installs them:

- **`deploy/udev/*.rules`** give a group access to devices that are root-only
  by default, such as `/dev/gpiochip*`, `/dev/pps*`, or `/dev/dma_heap/*`.
  The installer creates a group that a rule assigns with `GROUP=`, installs the
  rules in `/etc/udev/rules.d/`, and reapplies them to existing devices.
- **`deploy/polkit/*.rules`** allow D-Bus actions such as NetworkManager
  changes or reboots through logind. They need polkit 0.106 or later, which
  reads JavaScript rules from `/etc/polkit-1/rules.d/`.

```sh
# deploy/udev/60-amarconnect-gpio.rules
SUBSYSTEM=="gpio", KERNEL=="gpiochip*", GROUP="gpio", MODE="0660"
```

```js
// deploy/polkit/50-amarconnect-wifi.rules
polkit.addRule(function (action, subject) {
    if (action.id.indexOf("org.freedesktop.NetworkManager.") === 0 &&
        subject.user === "amarconnect-wifid") {
        return polkit.Result.YES;
    }
});
```

Name the files so they cannot collide with the system's own rules.
Reinstalling does not remove rules that the project no longer ships.

Common needs:

| Need | Grant |
|---|---|
| Serial GPS or USB IMU | `groups = ["dialout"]` |
| Camera (V4L2) | `groups = ["video"]` |
| I²C or SPI sensor | `groups = ["i2c"]` or `["spi"]`, with a udev rule where the distribution has no such group |
| Input-event sensor | `groups = ["input"]` |
| Wi-Fi through NetworkManager | polkit rule |
| Wi-Fi through `wpa_supplicant` | `groups = ["netdev"]` |
| Wi-Fi or CAN interface changes | `capabilities = ["CAP_NET_ADMIN"]` |
| Realtime control loop | `capabilities = ["CAP_SYS_NICE", "CAP_IPC_LOCK"]` |
| Setting the system clock | `capabilities = ["CAP_SYS_TIME"]` |
| Reboot or shutdown | polkit rule for logind |

The units set `NoNewPrivileges=`, so a daemon cannot gain privileges through
`sudo`, `pkexec`, or other setuid programs.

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

Each runtime directory belongs to its daemon's user and the `amarconnect`
group. Group members can connect to the sockets but cannot create, remove, or
replace them.

The broker unit has no privileges, so `network.listen` and
`network.quic_listen` must use ports 1024 or higher. `connectc units` rejects
lower ports.

## Generate and install

From the project directory:

```sh
connectc units      # or: make units
make validate
sudo -v && make install
```

`make install` builds as you, then runs `deploy/systemd/install.sh` with
`sudo`. The script creates the `amarconnect` group and any missing service
users, the device groups that the project's udev rules assign, and installs
the rules, the binaries, the deployment `project.toml`, and the units. It then
reloads systemd. It checks every requirement before it changes anything: a
group that neither exists nor comes from a project udev rule stops the install. It does not install `connectd` itself; put that binary at the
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

Build and install as above. Command-line clients need the `amarconnect`
group to reach the broker. Add your login to it, then start a new login
session:

```sh
sudo usermod -aG amarconnect "$USER"
```

Membership lets you call every local service, so grant it only to operators.
Run the watcher and a philosopher against the deployed configuration:

```sh
cd /opt/amarconnect
./bin/philosopherd watch
# In another terminal, from the same directory
./bin/philosopherd 1
```

`philosopherd` is not installed by default because it has no unit. Copy it to
`/opt/amarconnect/bin/` to try this.

Use `sudo systemctl restart connectd` to exercise state recovery. The watcher
reports the old sample as stale, then resyncs after the waiter republishes.
Check `journalctl -u connectd -u waiterd` for startup and listener failures.
An offline provider returns `Unavailable` and reports its configured service
as offline. A denied remote read returns `PermissionDenied`.
