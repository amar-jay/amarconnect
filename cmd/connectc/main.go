// Command connectc initializes projects and generates build files.
package main

import (
	"os"

	"github.com/amar-jay/amarconnect/internal/cliapp"
)

func main() {
	cmd := newCommand()
	cmd.Writer, cmd.ErrWriter = os.Stdout, os.Stderr
	os.Exit(cliapp.RunWithLogger(cmd, os.Args, consoleLogger(cmd)))
}
