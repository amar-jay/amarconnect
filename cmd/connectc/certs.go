package main

import (
	"context"
	"fmt"

	"github.com/amar-jay/amarconnect/internal/openssl"
	"github.com/urfave/cli/v3"
)

func certsCommand() *cli.Command {
	return &cli.Command{
		Name:      "certs",
		Usage:     "Create a CA and mTLS certificates for peer DNS identities",
		ArgsUsage: "DNS_NAME [DNS_NAME...]",
		Description: "Writes ca.pem and one .pem/.key pair per peer to a new directory. " +
			"Each filename uses the first DNS label. The full DNS name goes in the certificate's subject alternative name.",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "out", Value: "tls", Usage: "New directory for the certificate bundle"},
			&cli.IntFlag{Name: "days", Value: 30, Usage: "Certificate validity in days"},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			names := cmd.Args().Slice()
			out := cmd.String("out")
			if err := openssl.CreatePeerCertificates(ctx, out, cmd.Int("days"), names); err != nil {
				return err
			}
			_, err := fmt.Fprintf(cmd.Writer, "Created ca.pem and %d peer certificate/key pairs in %s\n", len(names), out)
			return err
		},
	}
}
