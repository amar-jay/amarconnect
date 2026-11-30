// Command connectd runs the lite Amarconnect broker.
package main

import (
	"os"

	"github.com/amar-jay/amarconnect/cmd/connectd/app"
)

func main() {
	os.Exit(app.Run(os.Args, nil, nil))
}
