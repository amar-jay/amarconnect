// Command connectd runs the lite Amarconnect broker.
package main

import (
	"os"

	"amarconnect/cmd/connectd/app"
)

func main() {
	os.Exit(app.Run(os.Args, nil, nil))
}
