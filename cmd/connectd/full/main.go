// Command connectd-full runs Amarconnect with QUIC and embedded Tailcat.
package main

import (
	"os"

	"amarconnect/cmd/connectd/app"
)

func main() {
	os.Exit(app.Run(os.Args, newTailcat))
}
