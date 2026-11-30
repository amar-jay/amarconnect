package main

import (
	"context"
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	"github.com/urfave/cli/v3"
)

func addCommand() *cli.Command {
	return &cli.Command{
		Name:  "add",
		Usage: "Add components to an Amarconnect project",
		Commands: []*cli.Command{
			addDaemonCommand(),
		},
	}
}

func addDaemonCommand() *cli.Command {
	return &cli.Command{
		Name:      "daemon",
		Usage:     "Add a signal-aware daemon starter",
		ArgsUsage: "NAME",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "dir", Value: ".", Usage: "Amarconnect project directory", TakesFile: true},
		},
		Action: func(_ context.Context, cmd *cli.Command) error {
			if cmd.Args().Len() != 1 {
				return fmt.Errorf("usage: connectc add daemon [--dir PATH] NAME")
			}
			return addDaemon(cmd.String("dir"), cmd.Args().First())
		},
	}
}

func addDaemon(dir, name string) error {
	if !token.IsIdentifier(name) || name == "_" || strings.ToLower(name) != name {
		return fmt.Errorf("invalid daemon name %q: use a lowercase Go identifier", name)
	}

	daemon := name
	if !strings.HasSuffix(daemon, "d") {
		daemon += "d"
	}

	projectDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(projectDir, "go.mod")); err != nil {
		return fmt.Errorf("%q is not a Go project: %w", dir, err)
	}

	template, err := projectTemplates.ReadFile("templates/daemon/main.go.tmpl")
	if err != nil {
		return err
	}
	source := []byte(strings.ReplaceAll(string(template), "{{DAEMON_NAME}}", daemon))
	daemonDir := filepath.Join(projectDir, daemon)
	if err := os.Mkdir(daemonDir, 0o755); err != nil {
		return fmt.Errorf("create daemon directory %q: %w", daemonDir, err)
	}
	if err := writeProjectFile(daemonDir, projectFile{name: "main.go", content: source}); err != nil {
		if removeErr := os.Remove(daemonDir); removeErr != nil {
			return fmt.Errorf("write daemon source: %w (cleanup %q: %v)", err, daemonDir, removeErr)
		}
		return err
	}
	return nil
}
