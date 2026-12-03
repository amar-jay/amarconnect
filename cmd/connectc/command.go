package main

import "github.com/urfave/cli/v3"

func newCommand() *cli.Command {
	return &cli.Command{
		Name:  "connectc",
		Usage: "Scaffold Amarconnect projects and daemons, generate bindings, and create peer certificates",
		Commands: []*cli.Command{
			initCommand(),
			addCommand(),
			validateCommand(),
			generateCommand(),
			unitsCommand(),
			certsCommand(),
			makefileCommand(),
		},
	}
}
