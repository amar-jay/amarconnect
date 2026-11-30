# Run a standalone project under systemd

Build the [Dining Philosophers scaffold](examples.md#start-a-project) and
install its directory at `/opt/amarconnect`. Install `connectd` in
`/usr/local/bin` and create a local `amarconnect` service user and group.
The two units run under that shared user. Keep the project files readable
by that user and any private keys readable only by their owner.

Use these endpoints in `/opt/amarconnect/project.toml`:

```toml
socket = "/run/amarconnect-broker/connectd.sock"

[services]
waiter = "/run/amarconnect-waiter/waiter.sock"
```

From the project checkout, validate before building and installing it. This
checks project configuration, peer policy, generated bindings, and required
tools without starting the broker or modifying project files:

```sh
cd /path/to/robot
make validate
```

The build host needs Go and, when schemas are present, `flatc`.
The broker checks credential-file access when it starts; remote networking can
remain unavailable while local messaging continues.

Copy [connectd.service](../examples/systemd/connectd.service) and
[waiterd.service](../examples/systemd/waiterd.service) into
`/etc/systemd/system/`. Enable both services:

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now connectd.service waiterd.service
```

Each unit owns its runtime directory, so restarting the broker leaves
the provider socket in place. As the service user, run the watcher and a
philosopher from the project directory:

```sh
cd /opt/amarconnect
sudo -u amarconnect ./bin/philosopherd watch
# In another terminal, from the same directory
sudo -u amarconnect ./bin/philosopherd 1
```

Use `sudo systemctl restart connectd` to exercise state recovery. The
watcher reports the old sample as stale, then resyncs after the waiter
republishes. Check `journalctl -u connectd -u waiterd` for startup and
listener failures. An offline provider returns `Unavailable` and
reports its configured service as offline. A denied remote read returns
`PermissionDenied`.
