// Command relayd serves DERP for Amarconnect peers using embedded Tailcat.
package main

import (
	"os"

	"github.com/amar-jay/amarconnect/internal/cliapp"
)

func main() {
	os.Exit(cliapp.Run(newCommand(), os.Args))
}
