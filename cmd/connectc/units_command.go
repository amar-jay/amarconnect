package main

import (
	"context"
	"fmt"
	"github.com/urfave/cli/v3"
	"log/slog"
	"os"
)

func unitsCommand() *cli.Command {
	return &cli.Command{
		Name:  "units",
		Usage: "Generate systemd units and an install script from the [systemd] table",
		Description: "Writes " + unitsDir + "/ with one unit for connectd and one per daemon listed under " +
			"[systemd.units], a deployment copy of project.toml with sockets under /run, install.sh, and uninstall.sh. " +
			"Run install.sh as root, for example through `make install`. Running it again upgrades: it restarts " +
			"changed units and removes units the project no longer has.",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "config", Value: "project.toml", Usage: "Path to project configuration", TakesFile: true},
		},
		Action: func(_ context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 0 {
				return fmt.Errorf("units takes no arguments")
			}
			plan, err := planUnits(cmd.String("config"))
			if err != nil {
				return err
			}
			for _, warning := range plan.warnings {
				slog.Warn(warning)
			}
			if err := writeGeneratedFiles(plan.outputs); err != nil {
				return err
			}
			orphans, err := plan.orphans()
			if err != nil {
				return err
			}
			for _, path := range orphans {
				if err := os.Remove(path); err != nil {
					return fmt.Errorf("remove stale %s: %w", path, err)
				}
			}
			return success(cmd, "Generated %d systemd units in %s", len(plan.units), plan.dir)
		},
	}
}
