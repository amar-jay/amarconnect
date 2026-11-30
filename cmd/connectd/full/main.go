// Command connectd-full runs Amarconnect with QUIC and embedded Tailcat.
package main

import (
	"os"

	"amarconnect/cmd/connectd/app"
	"amarconnect/internal/transport/quic"
	"amarconnect/internal/transport/tailcat"
)

func main() {
	os.Exit(app.Run(os.Args, tailcat.New, quic.New))
}
