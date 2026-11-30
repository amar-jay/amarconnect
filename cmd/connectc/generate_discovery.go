package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	namespacePattern = regexp.MustCompile(`\bnamespace\s+([\w.]+)\s*;`)
	rootPattern      = regexp.MustCompile(`\broot_type\s+(\w+)\s*;`)
	tablePattern     = regexp.MustCompile(`\btable\s+(\w+)\s*\(([^)]*)\)\s*\{`)
	attributePattern = regexp.MustCompile(`\b(connect_\w+)\s*:\s*("(?:[^"\\]|\\.)*")`)
	commentPattern   = regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*|"(?:[^"\\]|\\.)*"`)
	modulePattern    = regexp.MustCompile(`(?m)^\s*module\s+("[^"]+"|[^\s]+)`)
)

func discover(dir string) ([]target, error) {
	files, err := filepath.Glob(filepath.Join(dir, "schema", "*.fbs"))
	if err != nil {
		return nil, err
	}
	var bindings []binding
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		source := commentPattern.ReplaceAllStringFunc(string(data), func(match string) string {
			if match[0] == '/' {
				return " "
			}
			return match
		})
		namespace, root := namespacePattern.FindStringSubmatch(source), rootPattern.FindStringSubmatch(source)
		for _, table := range tablePattern.FindAllStringSubmatch(source, -1) {
			attrs := make(map[string]string)
			for _, match := range attributePattern.FindAllStringSubmatch(table[2], -1) {
				value, err := strconv.Unquote(match[2])
				if err != nil {
					return nil, fmt.Errorf("%s: %w", file, err)
				}
				if _, exists := attrs[match[1]]; exists {
					return nil, fmt.Errorf("%s: duplicate %s", file, match[1])
				}
				switch match[1] {
				case "connect_name", "connect_call", "connect_topic", "connect_request", "connect_request_id", "connect_state":
					attrs[match[1]] = value
				default:
					return nil, fmt.Errorf("%s: unknown attribute %s", file, match[1])
				}
			}
			if len(attrs) == 0 {
				continue
			}
			if len(root) == 0 || root[1] != table[1] || len(namespace) == 0 {
				return nil, fmt.Errorf("%s: messaging attributes require a namespaced root table", file)
			}
			b := binding{Name: attrs["connect_name"], Type: table[1], RequestType: attrs["connect_request"], RequestID: attrs["connect_request_id"], StateTopic: attrs["connect_state"], Import: strings.ReplaceAll(namespace[1], ".", "/"), Topic: attrs["connect_topic"]}
			if call, ok := attrs["connect_call"]; ok {
				b.Service, b.Operation, _ = strings.Cut(call, ".")
				if b.Service == "" || b.Operation == "" || b.Topic != "" {
					return nil, fmt.Errorf("%s: expected a service.operation call or a topic", file)
				}
			}
			bindings = append(bindings, b)
		}
	}
	if len(bindings) == 0 {
		return nil, fmt.Errorf("no messaging contracts found in %s", filepath.Join(dir, "schema"))
	}
	module, err := projectImport(dir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var targets []target
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasSuffix(entry.Name(), "d") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, entry.Name(), "main.go"), nil, parser.PackageClauseOnly)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if file.Name.Name != "main" {
			continue
		}
		t := target{Directory: entry.Name(), Package: "main"}
		for _, b := range bindings {
			b.Import = module + "/gen/" + b.Import
			b.Handler = b.Service != "" && entry.Name() == b.Service+"d"
			t.Bindings = append(t.Bindings, b)
		}
		targets = append(targets, t)
	}
	return targets, nil
}

func projectImport(dir string) (string, error) {
	project, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for parent := project; ; parent = filepath.Dir(parent) {
		data, err := os.ReadFile(filepath.Join(parent, "go.mod"))
		if err == nil {
			match := modulePattern.FindStringSubmatch(string(data))
			if len(match) == 0 {
				return "", fmt.Errorf("missing module in %s/go.mod", parent)
			}
			module := strings.Trim(match[1], `"`)
			relative, err := filepath.Rel(parent, project)
			if err != nil {
				return "", err
			}
			if relative != "." {
				module += "/" + filepath.ToSlash(relative)
			}
			return module, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		if filepath.Dir(parent) == parent {
			return "", fmt.Errorf("no go.mod found above %s", project)
		}
	}
}
