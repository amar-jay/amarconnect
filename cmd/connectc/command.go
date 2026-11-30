package main

import "github.com/urfave/cli/v3"

func newCommand() *cli.Command {
	return &cli.Command{
		Name:  "connectc",
		Usage: "Scaffold Amarconnect projects, generate bindings, and create peer certificates",
		Commands: []*cli.Command{
			initCommand(),
			generateCommand(),
			certsCommand(),
			makefileCommand(),
		},
	}
}
