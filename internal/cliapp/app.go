// Package cliapp provides the process lifecycle shared by executable commands.
package cliapp

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/urfave/cli/v3"
)

// Run executes a command with signal cancellation and returns its process exit
// code. Only main calls os.Exit, so cleanup finishes before the process exits.
func Run(cmd *cli.Command, args []string) int {
	return RunWithLogger(cmd, args, nil)
}

// RunWithLogger uses a command-specific logger and concise error messages.
// A nil logger preserves the daemon text logging format.
func RunWithLogger(cmd *cli.Command, args []string, logger *slog.Logger) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cmd.Writer == nil {
		cmd.Writer = os.Stdout
	}
	if cmd.ErrWriter == nil {
		cmd.ErrWriter = os.Stderr
	}
	if logger == nil {
		slog.SetDefault(slog.New(slog.NewTextHandler(cmd.ErrWriter, nil)))
	} else {
		slog.SetDefault(logger)
	}
	cmd.EnableShellCompletion = true
	// Prevent urfave/cli from exiting the process while command cleanup is pending.
	cmd.ExitErrHandler = func(context.Context, *cli.Command, error) {}

	if err := cmd.Run(ctx, args); err != nil {
		if logger == nil {
			slog.Error("command failed", "command", cmd.Name, "error", err)
		} else {
			logger.Error(err.Error())
		}
		var exitErr cli.ExitCoder
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		return 1
	}
	return 0
}
