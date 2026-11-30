// Command connectc initializes projects and generates build files.
package main

import (
	"os"

	"github.com/amar-jay/amarconnect/internal/cliapp"
)

func main() {
	os.Exit(cliapp.Run(newCommand(), os.Args))
}
