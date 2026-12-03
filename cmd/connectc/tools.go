package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

func checkTool(ctx context.Context, dir, name string, args ...string) error {
	_, err := runTool(ctx, dir, name, args...)
	return err
}

func runTool(ctx context.Context, dir, name string, args ...string) (string, error) {
	command := name
	if !filepath.IsAbs(command) && strings.ContainsRune(command, filepath.Separator) {
		command = filepath.Join(dir, command)
	} else if !strings.ContainsRune(command, filepath.Separator) {
		resolved, err := exec.LookPath(command)
		if err != nil {
			return "", fmt.Errorf("%s is unavailable: %w", name, err)
		}
		command = resolved
	}
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s failed: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return string(output), nil
}
