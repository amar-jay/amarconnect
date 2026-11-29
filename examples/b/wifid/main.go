// Command wifid demonstrates querying state from a simulated Wi-Fi provider.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	transport "amarconnect"
	"amarconnect/examples/b/gen/demo"
	"amarconnect/internal/cliapp"
	"github.com/urfave/cli/v3"
)

type provider struct {
	mu      sync.Mutex
	enabled bool
}

func (p *provider) Handle(ctx context.Context, req transport.Message, send func(transport.Message) error) error {
	if req.Kind != transport.KindHandle {
		return &transport.ReplyError{Code: transport.ErrorCodeInvalidArgument, Message: "expected a service request"}
	}
	if req.Operation == operationWifiStatus {
		return HandleWifiStatus(ctx, req, send, p.status)
	}
	p.mu.Lock()
	switch req.Operation {
	case "enable":
		p.enabled = true
	case "disable":
		p.enabled = false
	default:
		p.mu.Unlock()
		return &transport.ReplyError{Code: transport.ErrorCodeUnsupported, Message: "unknown Wi-Fi operation"}
	}
	enabled := p.enabled
	p.mu.Unlock()
	reply, err := encodeWifiStatus(&demo.WifiStateT{Enabled: enabled})
	if err != nil {
		return err
	}
	return send(reply)
}

func (p *provider) status(_ context.Context) (*demo.WifiStateT, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return &demo.WifiStateT{Enabled: p.enabled}, nil
}

func main() {
	os.Exit(cliapp.Run(&cli.Command{
		Name: "wifid",
		Commands: []*cli.Command{
			{Name: "serve", Flags: []cli.Flag{socketFlag("/tmp/amarconnect-b-wifid.sock")}, Action: serve},
			{Name: "status", Flags: []cli.Flag{socketFlag("/tmp/amarconnect-b.sock")}, Action: call},
			{Name: "enable", Flags: []cli.Flag{socketFlag("/tmp/amarconnect-b.sock")}, Action: call},
			{Name: "disable", Flags: []cli.Flag{socketFlag("/tmp/amarconnect-b.sock")}, Action: call},
		},
	}, os.Args))
}

func socketFlag(path string) cli.Flag {
	return &cli.StringFlag{Name: "socket", Value: path, Usage: "Unix socket path"}
}

func serve(ctx context.Context, cmd *cli.Command) error {
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: cmd.String("socket"), Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()
	return transport.Serve(ctx, listener, (&provider{}).Handle)
}

func call(ctx context.Context, cmd *cli.Command) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	attempt := func(_ func()) error {
		var enabled bool
		if cmd.Name == operationWifiStatus {
			state, err := WifiStatus(ctx, cmd.String("socket"))
			if err != nil {
				return err
			}
			enabled = state.Enabled
		} else {
			reply, err := transport.Exchange(ctx, cmd.String("socket"), transport.Message{
				Kind: transport.KindCall, Service: "wifi", Operation: cmd.Name,
			})
			if err != nil {
				return err
			}
			state, err := decodeWifiStatus(reply)
			if err != nil {
				return err
			}
			enabled = state.Enabled
		}
		value := "disabled"
		if enabled {
			value = "enabled"
		}
		fmt.Fprintln(cmd.Writer, value)
		return nil
	}
	if cmd.Name == "status" {
		return transport.RetryUnavailable(ctx, attempt)
	}
	return attempt(nil)
}
