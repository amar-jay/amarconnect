// Command connectd-full runs Amarconnect with QUIC and embedded Tailcat.
package main

import (
	"os"

	"github.com/amar-jay/amarconnect/cmd/connectd/app"
	"github.com/amar-jay/amarconnect/internal/transport/quic"
	"github.com/amar-jay/amarconnect/internal/transport/tailcat"
)

func main() {
	os.Exit(app.Run(os.Args, tailcat.New, quic.New))
}
