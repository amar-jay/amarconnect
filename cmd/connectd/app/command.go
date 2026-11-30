package app

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/amar-jay/amarconnect/internal/cliapp"
	"github.com/amar-jay/amarconnect/internal/peers"
	"github.com/urfave/cli/v3"
)

// Run starts the shared broker command for either build.
func Run(args []string, tailcat peers.TailcatFactory, quic peers.QUICFactory) int {
	return cliapp.Run(newCommand(tailcat, quic), args)
}

func newCommand(tailcat peers.TailcatFactory, quic peers.QUICFactory) *cli.Command {
	name := "connectd"
	if tailcat != nil {
		name = "connectd-full"
	}
	return &cli.Command{
		Name:  name,
		Usage: "Run the connectd Unix socket server",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "config", Usage: "Path to a TOML configuration file"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 0 {
				return fmt.Errorf("unexpected arguments: %v", cmd.Args().Slice())
			}
			if cmd.IsSet("config") && cmd.String("config") == "" {
				return fmt.Errorf("--config must not be empty")
			}
			cfg, err := loadConfig(cmd.String("config"))
			if err != nil {
				return err
			}
			dir := filepath.Dir(cmd.String("config"))
			return run(ctx, cfg, dir, tailcat, quic)
		},
	}
}
