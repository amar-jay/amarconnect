package main

import (
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// addDaemon creates the daemon starter and returns its directory.
func addDaemon(dir, name string) (string, error) {
	if !token.IsIdentifier(name) || name == "_" || strings.ToLower(name) != name {
		return "", fmt.Errorf("invalid daemon name %q: use a lowercase Go identifier", name)
	}

	daemon := name
	if !strings.HasSuffix(daemon, "d") {
		daemon += "d"
	}

	projectDir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(projectDir, "go.mod")); err != nil {
		return "", fmt.Errorf("%q is not a Go project: %w", dir, err)
	}

	template, err := projectTemplates.ReadFile("templates/daemon/main.go.tmpl")
	if err != nil {
		return "", err
	}
	source := []byte(strings.ReplaceAll(string(template), "{{DAEMON_NAME}}", daemon))
	daemonDir := filepath.Join(projectDir, daemon)
	if err := os.Mkdir(daemonDir, 0o755); err != nil {
		return "", fmt.Errorf("create daemon directory %q: %w", daemonDir, err)
	}
	if err := writeProjectFile(daemonDir, projectFile{name: "main.go", content: source}); err != nil {
		if removeErr := os.Remove(daemonDir); removeErr != nil {
			return "", fmt.Errorf("write daemon source: %w (cleanup %q: %v)", err, daemonDir, removeErr)
		}
		return "", err
	}
	return daemonDir, nil
}
