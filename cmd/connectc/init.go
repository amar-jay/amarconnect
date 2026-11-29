package main

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/urfave/cli/v3"
)

//go:embed philosopherd.go.tmpl
var philosopherDaemon string

//go:embed waiterd.go.tmpl
var waiterDaemon string

//go:embed forks.fbs.tmpl
var forkSchema string

func initCommand() *cli.Command {
	return &cli.Command{
		Name:      "init",
		Usage:     "Initialize an Amarconnect project in an empty directory",
		ArgsUsage: "MODULE [DIRECTORY]",
		Action: func(ctx context.Context, cmd *cli.Command) error {
			args := cmd.Args()
			if args.Len() < 1 || args.Len() > 2 || strings.HasPrefix(args.First(), "-") {
				return fmt.Errorf("usage: connectc init MODULE [DIRECTORY]")
			}
			dir := args.Get(1)
			if dir == "" {
				dir = "."
			}
			return initProject(ctx, dir, args.First())
		},
	}
}

func initProject(ctx context.Context, dir, module string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("project directory %q must be empty", dir)
	}

	goMod := exec.CommandContext(ctx, "go", "mod", "init", module)
	goMod.Dir = dir
	if output, err := goMod.CombinedOutput(); err != nil {
		return fmt.Errorf("go mod init: %w: %s", err, strings.TrimSpace(string(output)))
	}

	for _, name := range []string{"philosopherd", "waiterd", "schema"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			return err
		}
	}

	files := []struct{ name, content string }{
		{"Makefile", makefile},
		{"philosopherd/main.go", strings.ReplaceAll(philosopherDaemon, "{{MODULE}}", module)},
		{"waiterd/main.go", strings.ReplaceAll(waiterDaemon, "{{MODULE}}", module)},
		{"schema/forks.fbs", forkSchema},
		{"project.toml", "socket = \"/tmp/amarconnect.sock\"\n\n[services]\nwaiter = \"/tmp/amarconnect-waiterd.sock\"\n"},
		{".gitignore", "/bin/\n"},
	}
	for _, file := range files {
		path := filepath.Join(dir, file.name)
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		_, writeErr := out.WriteString(file.content)
		closeErr := out.Close()
		if writeErr != nil {
			return writeErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
