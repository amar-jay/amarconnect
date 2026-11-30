// Command wifid demonstrates querying state from a simulated Wi-Fi provider.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	transport "github.com/amar-jay/amarconnect"
	"github.com/amar-jay/amarconnect/examples/b/gen/demo"
	"github.com/amar-jay/amarconnect/internal/cliapp"
	"github.com/urfave/cli/v3"
)

type provider struct {
	mu      sync.Mutex
	enabled bool
	changes chan struct{}
}

func (p *provider) Handle(ctx context.Context, req transport.Message, send func(transport.Message) error) error {
	if req.Kind != transport.KindHandle {
		return &transport.ReplyError{Code: transport.ErrorCodeInvalidArgument, Message: "expected a service request"}
	}
	if req.Operation == operationWifiStatus {
		return HandleWifiStatus(ctx, req, send, p.status)
	}
	p.mu.Lock()
	previous := p.enabled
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
	if enabled != previous {
		select {
		case p.changes <- struct{}{}:
		default:
		}
	}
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
			{Name: "serve", Action: serve},
			{Name: "watch", Usage: "Watch Wi-Fi state and freshness", Flags: []cli.Flag{
				&cli.DurationFlag{Name: "max-age", Value: 90 * time.Second, Usage: "Maximum age of a Wi-Fi snapshot"},
			}, Action: watchState},
			{Name: "latest", Usage: "Read the broker’s cached Wi-Fi state", Action: latest},
			{Name: "status", Action: call},
			{Name: "enable", Action: call},
			{Name: "disable", Action: call},
		},
	}, os.Args))
}

func serve(ctx context.Context, _ *cli.Command) error {
	return transport.ServeUnixConfigured(ctx, "wifi", transport.UnixServeOptions{}, func(ctx context.Context, sockets transport.ProjectSockets) transport.RequestHandler {
		p := &provider{changes: make(chan struct{}, 1)}
		go func() {
			err := MaintainWifiStatusState(ctx, sockets.Socket, time.Minute, p.changes, p.status)
			if err != nil && ctx.Err() == nil {
				slog.Error("Wi-Fi state publisher stopped", "error", err)
			}
		}()
		return p.Handle
	})
}

func call(ctx context.Context, cmd *cli.Command) error {
	sockets, err := transport.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	attempt := func(_ func()) error {
		var enabled bool
		if cmd.Name == operationWifiStatus {
			state, err := WifiStatus(ctx, sockets.Socket)
			if err != nil {
				return err
			}
			enabled = state.Enabled
		} else {
			reply, err := transport.Exchange(ctx, sockets.Socket, transport.Message{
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
		return printState(cmd, enabled)
	}
	if cmd.Name == "status" {
		return transport.RetryUnavailable(ctx, attempt)
	}
	return attempt(nil)
}

func latest(ctx context.Context, cmd *cli.Command) error {
	sockets, err := transport.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	state, err := LatestWifiStatusState(ctx, sockets.Socket)
	if err != nil {
		return err
	}
	return printState(cmd, state.Enabled)
}

func printState(cmd *cli.Command, enabled bool) error {
	value := "disabled"
	if enabled {
		value = "enabled"
	}
	_, err := fmt.Fprintln(cmd.Writer, value)
	return err
}

func watchState(ctx context.Context, cmd *cli.Command) error {
	sockets, err := transport.LoadProjectSockets("project.toml")
	if err != nil {
		return err
	}
	err = WatchWifiStatusState(ctx, sockets.Socket, cmd.Duration("max-age"), func(state *demo.WifiStateT, update transport.StateUpdate) error {
		_, err := fmt.Fprintf(cmd.Writer, "enabled=%t published_at=%s resync=%t stale=%t\n",
			state.Enabled, time.Unix(0, update.Message.StatePublishedUnixNanos).UTC().Format(time.RFC3339Nano),
			update.Resync, update.Stale)
		return err
	})
	if ctx.Err() != nil && err == ctx.Err() {
		return nil
	}
	return err
}
