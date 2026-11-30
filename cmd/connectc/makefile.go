package main

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/urfave/cli/v3"
)

//go:embed templates/project/Makefile
var makefile string

func makefileCommand() *cli.Command {
	return &cli.Command{
		Name:  "makefile",
		Usage: "Print a Makefile for building daemons and generating bindings",
		Action: func(_ context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 0 {
				return fmt.Errorf("makefile takes no arguments")
			}
			_, err := fmt.Fprint(cmd.Writer, makefile)
			return err
		},
	}
}
