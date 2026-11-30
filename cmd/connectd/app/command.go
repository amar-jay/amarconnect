package app

import (
	"context"
	"fmt"
	"path/filepath"

	"amarconnect/internal/cliapp"
	"amarconnect/internal/peers"
	"amarconnect/internal/transport/peerrpc"
	"github.com/urfave/cli/v3"
)

type TailcatFactory func(peers.Config, string) (peerrpc.Tailcat, error)

// Run starts the shared broker command for either build.
func Run(args []string, tailcat TailcatFactory) int {
	return cliapp.Run(newCommand(tailcat), args)
}

func newCommand(tailcat TailcatFactory) *cli.Command {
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
			return run(ctx, cfg, filepath.Dir(cmd.String("config")), tailcat)
		},
	}
}
