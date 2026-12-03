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
connectd = "/usr/local/bin/connectd"   # default; where install.sh puts the broker

[systemd.units.waiterd]                # defaults are enough for this daemon

[systemd.units.wifid]
args = ["serve"]
capabilities = ["CAP_NET_ADMIN"]       # change Wi-Fi settings without root

[systemd.units.gpsd]
devices = { "/dev/serial/by-id/usb-u-blox_GNSS-if00" = "rw" }   # the serial GPS receiver
```

Each unit accepts these settings:

| Setting | Default | Effect |
|---|---|---|
| `args` | none | Arguments after the binary, such as a `serve` subcommand. |
| `services` | `<daemon minus d>` if listed in `[services]` | Services whose sockets this daemon creates. |
| `user` | `amarconnect-<daemon>` | Account the daemon runs as. `install.sh` creates it if missing. |
| `devices` | none | Device files the daemon opens, each with `"r"`, `"w"`, or `"rw"` access. `install.sh` grants what that access needs on the robot. |
| `groups` | none | Extra groups for access that is not a device file, such as `netdev` or `bluetooth`. |
| `capabilities` | none | Linux capabilities granted to a non-root user, such as `CAP_NET_ADMIN`. |
| `force_root` | `false` | Run as root. With `capabilities`, root is limited to those capabilities. |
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

1. **Device access:** list the device in `devices`. Group names differ
   between distributions, so `install.sh` looks up each device's group on the
   robot and grants it. See [Devices](#devices).
2. **A specific kernel privilege:** add the capability. The unit grants it to
   the unprivileged user and drops every other capability.
3. **Root:** set `force_root = true` when the first two are not enough, such
   as for a vendor tool that only runs as root. Add `capabilities` to limit what
   root can do. A bug in a root service can affect the whole device, so
   `connectc units`, `make validate`, the generated unit file, and `install.sh`
   all say which services run as root. `connectc` also warns about
   `CAP_SYS_ADMIN`.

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
| Serial GPS or USB IMU | `devices = { "/dev/serial/by-id/..." = "rw" }` |
| Camera (V4L2) | `devices = { "/dev/video0" = "rw" }` |
| I²C or SPI sensor | `devices = { "/dev/i2c-1" = "rw" }` or `{ "/dev/spidev0.0" = "rw" }`, with a udev rule where the device is root-only |
| Input-event sensor | `devices = { "/dev/input/by-id/..." = "r" }` |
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

## Devices

Each device states the access the daemon needs:

| Access | Meaning |
|---|---|
| `"r"` | Read only, such as a sensor the daemon only reads. |
| `"w"` | Write only, such as an LED or a trigger. |
| `"rw"` | Read and write. Most devices need this, including serial ports, I²C and SPI buses, and cameras, because the daemon sends commands or configures them. |

```toml
[systemd.units.imud]
devices = { "/dev/i2c-1" = "rw", "/dev/iio:device0" = "r" }
```

`install.sh` runs on the robot, so it sees the robot's actual device
permissions. After it applies the project's udev rules, it checks each device
for its access:

| Device | Result |
|---|---|
| Everyone has the access | Nothing to grant. |
| A group other than `root` has the access | The group is granted. |
| Otherwise | The install stops. Add a udev rule in `deploy/udev` that assigns a group with that access. |
| Not present, granted by an earlier install | Its recorded group is kept. |
| Not present, never seen | A warning. Connect it and run `install.sh` again. |

The granted groups go in a drop-in,
`/etc/systemd/system/<daemon>.service.d/50-amarconnect-devices.conf`, so the
generated unit stays the same on every robot. The drop-in records each
device's group, so reinstalling while a device is unplugged keeps its access.
Access ends only when you remove the device from `devices`. Removing all
`devices` removes the drop-in on the next install. Restart the daemon after an
install changes its groups. Unplugging a device while the daemon runs does not
change its groups; udev gives the device the same group when it returns.

Prefer stable names such as `/dev/serial/by-id/...` over `/dev/ttyUSB0`, whose
number can change between boots. A device that was never present during an
install has no recorded group; connect it and rerun `install.sh`. `force_root` units already open
any device, so `connectc` rejects `devices` on them.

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
make validate
sudo -v && make install
```

`make install` regenerates `deploy/systemd/` from `project.toml`, so the
installer always matches the current configuration. It builds as you, then
runs `deploy/systemd/install.sh` with `sudo`. Run `connectc units` (or
`make units`) on its own to review the generated files first.

The script creates the `amarconnect` group and any missing service
users, the device groups that the project's udev rules assign, and installs
the rules, the binaries, the deployment `project.toml`, and the units. It then
reloads systemd. It checks every requirement before it changes anything: a
group that neither exists nor comes from a project udev rule stops the
install.

`make install` also builds `connectd` from the project's Amarconnect version
and installs it at the configured `connectd` path, so the broker matches the
daemons. Projects that use QUIC or Tailcat need `connectd-full`, which lives in
a separate Go module. Build it once and pass it with
`make install CONNECTD_BIN=/path/to/connectd-full`. `connectc units` warns when
a project needs it, and `install.sh` refuses to install the lite broker for
such a project.

The script does not copy network credentials. Use absolute paths for them on
the device, or install them under the prefix. `connectc units` warns about
relative credential paths.

Start the services:

```sh
sudo systemctl enable --now connectd.service waiterd.service
```

## Upgrade and uninstall

Run `make install`, or the bundle's `install.sh`, again to upgrade. The script
records what it installs in `<prefix>/install-manifest` and compares each file
with the installed copy:

- It writes only files whose contents changed, then restarts the units they
  affect: a daemon's binary, unit file or device drop-in restarts that daemon,
  a new `connectd` restarts the broker, and a changed `project.toml` restarts
  every unit. It uses `systemctl try-restart`, so stopped units stay stopped.
  Daemons keep running while the broker restarts.
- It stops, disables and removes units, binaries, and udev and polkit rules
  that an earlier install added and the project no longer has.
- Without a bundled `connectd`, it keeps the one an earlier install added.

The first install with this script does not know about files from an older
install script. Remove a unit you dropped before that by hand.

To remove the project, run the copy of `uninstall.sh` that `install.sh`
places under the prefix:

```sh
sudo sh /opt/amarconnect/uninstall.sh
```

It stops and disables the units and removes every file in the manifest. It
removes the prefix only when nothing else is left there, such as network
credentials. It leaves the service users and groups, because files and udev
rules may still refer to them, and prints the `userdel` and `groupdel`
commands for the accounts `install.sh` created.

Commit `deploy/systemd/` with the project. `make validate` reports units that
are missing, edited by hand, or left over from a removed daemon, and
`connectc units` regenerates or removes them.

## Ship to a robot

`make install` builds and installs on the same machine. To deploy to a robot,
build a bundle on your workstation instead. The robot then needs no Go
toolchain, `flatc`, or project checkout:

```sh
make bundle GOARCH=arm64              # 64-bit Raspberry Pi OS
make bundle GOARCH=arm GOARM=7        # 32-bit Raspberry Pi OS
scp dist/robot-linux-arm64.tar.gz pi@robot:
ssh pi@robot 'tar -xzf robot-linux-arm64.tar.gz && sudo sh robot-linux-arm64/deploy/systemd/install.sh'
```

`make bundle` regenerates the units, cross-compiles every daemon and
`connectd` as static binaries, and packs them with `deploy/` into
`dist/<project>-linux-<arch>.tar.gz`. `GOARCH` defaults to the
workstation's architecture. Add `CONNECTD_BIN=/path/to/connectd-full`, built
for the robot's architecture, for projects that use QUIC or Tailcat. The
install script runs the same checks on the robot as it does locally, and
device groups are resolved against the robot's own hardware.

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
