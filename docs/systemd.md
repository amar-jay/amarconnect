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

Validate the configuration with the broker build you plan to deploy. This
check verifies configured peer credentials without opening listeners.

```sh
sudo -u amarconnect /usr/local/bin/connectd --check-config --config /opt/amarconnect/project.toml
```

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
