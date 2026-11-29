// Command wifid demonstrates querying state from a simulated Wi-Fi provider.
package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"amarconnect/api/frame"
	"amarconnect/internal/cliapp"
	"amarconnect/internal/transport"
	"github.com/urfave/cli/v3"
)

type provider struct {
	mu      sync.Mutex
	enabled bool
}

func (p *provider) Handle(_ context.Context, req transport.Message, send func(transport.Message) error) error {
	p.mu.Lock()

	if req.Kind != frame.KindHandle {
		p.mu.Unlock()
		return &transport.ReplyError{Code: frame.ErrorCodeInvalidArgument, Message: "expected a service request"}
	}
	switch req.Operation {
	case "status":
	case "enable":
		p.enabled = true
	case "disable":
		p.enabled = false
	default:
		p.mu.Unlock()
		return &transport.ReplyError{Code: frame.ErrorCodeUnsupported, Message: "unknown Wi-Fi operation"}
	}
	enabled := p.enabled
	p.mu.Unlock()
	return send(WifiState(enabled))
}

func main() {
	os.Exit(cliapp.Run(&cli.Command{
		Name: "wifid",
		Commands: []*cli.Command{
			{Name: "serve", Flags: []cli.Flag{socketFlag("/tmp/amarconnect-wifid.sock")}, Action: serve},
			{Name: "status", Flags: []cli.Flag{socketFlag("/tmp/connectd.sock")}, Action: call},
			{Name: "enable", Flags: []cli.Flag{socketFlag("/tmp/connectd.sock")}, Action: call},
			{Name: "disable", Flags: []cli.Flag{socketFlag("/tmp/connectd.sock")}, Action: call},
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
		reply, err := transport.Exchange(ctx, cmd.String("socket"), transport.Message{
			Kind: frame.KindCall, Service: "wifi", Operation: cmd.Name,
		})
		if err != nil {
			return err
		}
		enabled, err := DecodeWifiState(reply)
		if err != nil {
			return err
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
