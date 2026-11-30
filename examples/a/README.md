# Device A · operator console

A runs `operatord`, which reads the typed `safety/status` operation from C
through A's local broker. The request travels over mutually authenticated
TCP/TLS; the operator daemon has no direct connection to C.

```sh
go -C examples/a run ./operatord status
go -C examples/a run ./operatord watch
```

These commands require A's broker and C's safety service to be running with
valid peer certificates and network configuration. The complete setup,
including those credentials and the other device daemons, is provided by the
[Docker smoke test](../README.md#run-the-complete-scenario).
