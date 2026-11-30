package main

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/urfave/cli/v3"
)

const amarconnectModule = "github.com/amar-jay/amarconnect"

//go:embed templates/project/philosopherd/main.go.tmpl
var philosopherDaemon string

//go:embed templates/project/waiterd/main.go.tmpl
var waiterDaemon string

//go:embed templates/project/schema/forks.fbs.tmpl
var forkSchema string

//go:embed templates/project/schema/table_status.fbs.tmpl
var tableStatusSchema string

//go:embed templates/project/project.toml
var projectConfig string

func initCommand() *cli.Command {
	return &cli.Command{
		Name:      "init",
		Usage:     "Initialize an Amarconnect project in an empty directory",
		ArgsUsage: "MODULE [DIRECTORY]",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "amarconnect", Usage: "Use a local Amarconnect checkout at PATH", TakesFile: true},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			args := cmd.Args()
			if args.Len() < 1 || args.Len() > 2 || strings.HasPrefix(args.First(), "-") {
				return fmt.Errorf("usage: connectc init MODULE [DIRECTORY]")
			}
			dir := args.Get(1)
			if dir == "" {
				dir = "."
			}
			return initProject(ctx, dir, args.First(), cmd.String("amarconnect"))
		},
	}
}

func initProject(ctx context.Context, dir, module, checkout string) error {
	var dependencyArgs []string
	if checkout != "" {
		path, err := filepath.Abs(checkout)
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(path, "go.mod")); err != nil {
			return fmt.Errorf("Amarconnect checkout: %w", err)
		}
		dependencyArgs = []string{"-require=" + amarconnectModule + "@v0.0.0", "-replace=" + amarconnectModule + "=" + path}
	} else if info, ok := debug.ReadBuildInfo(); ok && info.Main.Path == amarconnectModule &&
		strings.HasPrefix(info.Main.Version, "v") {
		dependencyArgs = []string{"-require=" + amarconnectModule + "@" + info.Main.Version}
	}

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
	if len(dependencyArgs) != 0 {
		edit := exec.CommandContext(ctx, "go", append([]string{"mod", "edit"}, dependencyArgs...)...)
		edit.Dir = dir
		if output, err := edit.CombinedOutput(); err != nil {
			return fmt.Errorf("go mod edit: %w: %s", err, strings.TrimSpace(string(output)))
		}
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
		{"schema/table_status.fbs", tableStatusSchema},
		{"project.toml", projectConfig},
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
