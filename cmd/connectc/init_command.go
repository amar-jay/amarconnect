package main

import (
	"context"
	"fmt"
	"github.com/urfave/cli/v3"
	"strings"
)

func initCommand() *cli.Command {
	return &cli.Command{
		Name:      "init",
		Usage:     "Initialize an Amarconnect project from a built-in template",
		ArgsUsage: "MODULE [DIRECTORY]",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:  "template",
				Value: defaultInitTemplate,
				Usage: initTemplateUsage(),
			},
			&cli.StringFlag{Name: "amarconnect", Usage: "Use a local Amarconnect checkout at PATH", TakesFile: true},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			args := cmd.Args()
			if args.Len() < 1 || args.Len() > 2 || strings.HasPrefix(args.First(), "-") {
				return fmt.Errorf("usage: connectc init [--template NAME] MODULE [DIRECTORY]")
			}
			dir := args.Get(1)
			if dir == "" {
				dir = "."
			}
			if err := initProject(ctx, dir, args.First(), cmd.String("amarconnect"), cmd.String("template")); err != nil {
				return err
			}
			return success(cmd, "Created %s project in %s", cmd.String("template"), dir)
		},
	}
}
