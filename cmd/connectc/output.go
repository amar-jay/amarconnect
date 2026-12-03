package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/lmittmann/tint"
	"github.com/urfave/cli/v3"
	"golang.org/x/term"
)

// Command results go to stdout; diagnostics go through slog to stderr.
// Choose color for each destination independently so redirected output is plain.
func colorOutput(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func success(cmd *cli.Command, format string, args ...any) error {
	label := "OK"
	if colorOutput(cmd.Writer) {
		label = "\x1b[32mOK\x1b[0m"
	}
	_, err := fmt.Fprintf(cmd.Writer, "%s %s\n", label, fmt.Sprintf(format, args...))
	return err
}

func consoleLogger(cmd *cli.Command) *slog.Logger {
	return slog.New(tint.NewHandler(cmd.ErrWriter, &tint.Options{
		NoColor: !colorOutput(cmd.ErrWriter),
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if len(groups) == 0 && attr.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return attr
		},
	}))
}
