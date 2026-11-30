package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/urfave/cli/v3"
)

const (
	amarconnectModule   = "github.com/amar-jay/amarconnect"
	defaultInitTemplate = "minimal"
)

//go:embed templates/project
var projectTemplates embed.FS

type initTemplate struct {
	name, description, directory string
}

var initTemplates = []initTemplate{
	{name: "minimal", description: "minimal signal-aware daemon", directory: "templates/project/minimal"},
	{name: "service", description: "typed request/reply provider and client", directory: "templates/project/service"},
	{name: "stateful", description: "state publisher and recoverable watcher", directory: "templates/project/stateful"},
	{name: "dining", description: "Dining Philosophers typed messaging example", directory: "templates/project/dining"},
}

func initCommand() *cli.Command {
	return &cli.Command{
		Name:      "init",
		Usage:     "Initialize an Amarconnect project from a built-in template",
		ArgsUsage: "MODULE [DIRECTORY]",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:  "template",
				Value: defaultInitTemplate,
				Usage: initTemplateUsage(),
			},
			&cli.StringFlag{Name: "amarconnect", Usage: "Use a local Amarconnect checkout at PATH", TakesFile: true},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			args := cmd.Args()
			if args.Len() < 1 || args.Len() > 2 || strings.HasPrefix(args.First(), "-") {
				return fmt.Errorf("usage: connectc init [--template NAME] MODULE [DIRECTORY]")
			}
			dir := args.Get(1)
			if dir == "" {
				dir = "."
			}
			return initProject(ctx, dir, args.First(), cmd.String("amarconnect"), cmd.String("template"))
		},
	}
}

func initProject(ctx context.Context, dir, module, checkout, templateName string) error {
	template, ok := findInitTemplate(templateName)
	if !ok {
		return fmt.Errorf("unknown project template %q (choose %s)", templateName, strings.Join(initTemplateNames(), ", "))
	}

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

	files := []projectFile{
		{name: "Makefile", content: []byte(makefile)},
		{name: ".gitignore", content: []byte("/bin/\n")},
	}
	err = fs.WalkDir(projectTemplates, template.directory, func(source string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(template.directory, filepath.FromSlash(source))
		if err != nil {
			return err
		}
		content, err := projectTemplates.ReadFile(source)
		if err != nil {
			return err
		}
		files = append(files, projectFile{
			name:    strings.TrimSuffix(relative, ".tmpl"),
			content: []byte(strings.ReplaceAll(string(content), "{{MODULE}}", module)),
		})
		return nil
	})
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := writeProjectFile(dir, file); err != nil {
			return err
		}
	}
	return nil
}

type projectFile struct {
	name    string
	content []byte
}

func findInitTemplate(name string) (initTemplate, bool) {
	for _, template := range initTemplates {
		if template.name == name {
			return template, true
		}
	}
	return initTemplate{}, false
}

func initTemplateUsage() string {
	choices := make([]string, 0, len(initTemplates))
	for _, template := range initTemplates {
		choices = append(choices, template.name+": "+template.description)
	}
	return "Project template (" + strings.Join(choices, "; ") + ")"
}

func initTemplateNames() []string {
	names := make([]string, 0, len(initTemplates))
	for _, template := range initTemplates {
		names = append(names, template.name)
	}
	return names
}

func writeProjectFile(dir string, file projectFile) error {
	path := filepath.Join(dir, file.name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := out.Write(file.content)
	closeErr := out.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}
