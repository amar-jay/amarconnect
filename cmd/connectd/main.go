// Command connectd runs a hello-world Unix socket server.
package main

import (
	"os"

	"amarconnect/internal/cliapp"
)

func main() {
	os.Exit(cliapp.Run(newCommand(), os.Args))
}
