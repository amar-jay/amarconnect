package main

import (
	"context"
	"fmt"
	"github.com/urfave/cli/v3"
	"os"
)

func unitsCommand() *cli.Command {
	return &cli.Command{
		Name:  "units",
		Usage: "Generate systemd units and an install script from the [systemd] table",
		Description: "Writes " + unitsDir + "/ with one unit for connectd and one per daemon listed under " +
			"[systemd.units], a deployment copy of project.toml with sockets under /run, and install.sh. " +
			"Run install.sh as root, for example with `sudo make install`.",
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
				fmt.Fprintln(cmd.ErrWriter, "warning: "+warning)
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
			_, err = fmt.Fprintf(cmd.Writer, "Generated %d systemd units in %s\n", len(plan.units), unitsDir)
			return err
		},
	}
}
