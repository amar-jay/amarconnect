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
		Usage:     "Create demo certificates or use a persistent CA",
		ArgsUsage: "DNS_NAME [DNS_NAME...]",
		Description: "Writes ca.pem and one .pem/.key pair per peer to a new directory. " +
			"Each filename uses the first DNS label. The full DNS name goes in the certificate's subject alternative name. " +
			"The default mode creates an ephemeral demo CA; use init-ca and issue for a persistent CA.",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "out", Value: "tls", Usage: "New directory for the certificate bundle"},
			&cli.IntFlag{Name: "days", Value: 30, Usage: "Certificate validity in days"},
		},
		Commands: []*cli.Command{
			{
				Name:  "init-ca",
				Usage: "Create a persistent peer signing CA",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "out", Value: "ca", Usage: "New CA directory"},
					&cli.IntFlag{Name: "days", Value: 3650, Usage: "CA certificate validity in days"},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					if cmd.Args().Len() != 0 {
						return fmt.Errorf("certs init-ca takes no arguments")
					}
					out := cmd.String("out")
					if err := openssl.CreateCA(ctx, out, cmd.Int("days")); err != nil {
						return err
					}
					_, err := fmt.Fprintf(cmd.Writer, "Created persistent CA certificate and signing key in %s\n", out)
					return err
				},
			},
			{
				Name:      "issue",
				Usage:     "Issue peer certificates using an existing CA",
				ArgsUsage: "DNS_NAME [DNS_NAME...]",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "ca-dir", Value: "ca", Usage: "Directory containing ca.pem and ca.key"},
					&cli.StringFlag{Name: "out", Value: "tls", Usage: "New directory for the peer certificate bundle"},
					&cli.IntFlag{Name: "days", Value: 30, Usage: "Peer certificate validity in days"},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					out := cmd.String("out")
					caDir := cmd.String("ca-dir")
					identities := cmd.Args().Slice()
					if err := openssl.IssuePeerCertificates(ctx, caDir, out, cmd.Int("days"), identities); err != nil {
						return err
					}
					_, err := fmt.Fprintf(cmd.Writer, "Issued %d peer certificate/key pairs in %s using CA %s\n", len(identities), out, caDir)
					return err
				},
			},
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
