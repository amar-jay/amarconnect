// Command wifid demonstrates querying state from a simulated Wi-Fi provider.
package main

import (
	"context"
	"fmt"
	"log/slog"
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
			{Name: "serve", Flags: []cli.Flag{
				socketFlag("/tmp/amarconnect-b-wifid.sock"),
				&cli.StringFlag{Name: "broker", Value: "/tmp/amarconnect-b.sock", Usage: "Broker socket for publishing state"},
			}, Action: serve},
			{Name: "watch", Usage: "Watch Wi-Fi state and freshness", Flags: []cli.Flag{
				socketFlag("/tmp/amarconnect-b.sock"),
				&cli.DurationFlag{Name: "max-age", Value: 90 * time.Second, Usage: "Maximum age of a Wi-Fi snapshot"},
			}, Action: watchState},
			{Name: "latest", Usage: "Read the broker’s cached Wi-Fi state", Flags: []cli.Flag{socketFlag("/tmp/amarconnect-b.sock")}, Action: latest},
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
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p := &provider{changes: make(chan struct{}, 1)}
	go func() {
		err := transport.PublishState(ctx, cmd.String("broker"), wifiTopic, time.Minute, p.changes, func(ctx context.Context) (transport.Message, error) {
			state, err := p.status(ctx)
			if err != nil {
				return transport.Message{}, err
			}
			return encodeWifiStatus(state)
		})
		if err != nil && ctx.Err() == nil {
			slog.Error("Wi-Fi state publisher stopped", "error", err)
		}
	}()
	return transport.Serve(ctx, listener, p.Handle)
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
		return printState(cmd, enabled)
	}
	if cmd.Name == "status" {
		return transport.RetryUnavailable(ctx, attempt)
	}
	return attempt(nil)
}

const wifiTopic = "wifi.state"

func latest(ctx context.Context, cmd *cli.Command) error {
	reply, err := transport.Exchange(ctx, cmd.String("socket"), transport.Message{Kind: transport.KindLatest, Topic: wifiTopic})
	if err != nil {
		return err
	}
	state, err := decodeWifiStatus(reply)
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
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var outputErr error
	err := transport.WatchState(ctx, cmd.String("socket"), wifiTopic, cmd.Duration("max-age"), func(update transport.StateUpdate) {
		state, err := decodeWifiStatus(update.Message)
		if err != nil {
			outputErr = err
			cancel()
			return
		}
		_, outputErr = fmt.Fprintf(cmd.Writer, "enabled=%t published_at=%s resync=%t stale=%t\n",
			state.Enabled, time.Unix(0, update.Message.StatePublishedUnixNanos).UTC().Format(time.RFC3339Nano),
			update.Resync, update.Stale)
		if outputErr != nil {
			cancel()
		}
	})
	if outputErr != nil {
		return outputErr
	}
	if ctx.Err() != nil {
		return nil
	}
	return err
}
