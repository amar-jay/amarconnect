package main

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"github.com/pelletier/go-toml/v2"
	"go/format"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

//go:embed templates/bindings.go.tmpl
var bindingsTemplate string

type binding struct {
	Name, Import, Type        string
	RequestType               string `toml:"request_type"`
	RequestID                 string `toml:"request_id"`
	StateTopic                string `toml:"state_topic"`
	Service, Operation, Topic string
	Handler                   bool
}

type target struct {
	Directory, Package string
	Bindings           []binding
}

func generatedBindings(ctx context.Context, path string, required, allowEmpty bool, flatc string) (map[string][]byte, error) {
	var config struct {
		LocalSocket    string         `toml:"local_socket"`
		ServiceAliases map[string]any `toml:"service_aliases"`
		TopicAliases   map[string]any `toml:"topic_aliases"`
		Network        map[string]any
		Socket         string
		Services       map[string]string
		PubSub         map[string]int
		Systemd        map[string]any `toml:"systemd"`
		Codegen        struct{ Targets []target }
	}
	f, err := os.Open(path)
	if err == nil {
		defer f.Close()
		if err := toml.NewDecoder(f).DisallowUnknownFields().Decode(&config); err != nil {
			return nil, fmt.Errorf("decode %s: %w", path, err)
		}
	} else if required || !os.IsNotExist(err) {
		return nil, err
	}
	targets := config.Codegen.Targets
	if targets == nil {
		schemas, err := filepath.Glob(filepath.Join(filepath.Dir(path), "schema", "*.fbs"))
		if err != nil {
			return nil, err
		}
		if allowEmpty && len(schemas) == 0 {
			return map[string][]byte{}, nil
		}
		var foundMessagingContracts bool
		targets, foundMessagingContracts, err = discover(ctx, filepath.Dir(path), flatc)
		if err != nil {
			return nil, err
		}
		if !foundMessagingContracts {
			if len(schemas) != 0 {
				return map[string][]byte{}, nil
			}
			return nil, fmt.Errorf("no messaging contracts found in %s", filepath.Join(filepath.Dir(path), "schema"))
		}
	}
	if len(targets) == 0 && !allowEmpty {
		return nil, fmt.Errorf("no codegen targets")
	}

	tmpl, err := template.New("binding").Parse(bindingsTemplate)
	if err != nil {
		return nil, err
	}
	outputs := make(map[string][]byte)
	for _, target := range targets {
		if !filepath.IsLocal(target.Directory) || !token.IsIdentifier(target.Package) || target.Package == "_" || len(target.Bindings) == 0 {
			return nil, fmt.Errorf("invalid generation target %q", target.Directory)
		}
		for _, b := range target.Bindings {
			if !token.IsExported(b.Name) || !token.IsIdentifier(b.Name) || !token.IsExported(b.Type) || !token.IsIdentifier(b.Type) || b.Import == "" {
				return nil, fmt.Errorf("invalid binding %q in %s", b.Name, target.Directory)
			}
			if b.RequestType != "" && (!token.IsIdentifier(b.RequestType) || !token.IsExported(b.RequestType)) {
				return nil, fmt.Errorf("%s: request_type must be an exported Go type name", b.Name)
			}
			if b.RequestID != "" && (b.RequestType == "" || !validPayloadID(b.RequestID)) {
				return nil, fmt.Errorf("%s: request_id requires a request type and four printable ASCII characters", b.Name)
			}
			if b.Topic != "" {
				if b.Service != "" || b.Operation != "" || b.Handler || b.RequestType != "" || b.StateTopic != "" {
					return nil, fmt.Errorf("%s: topic cannot define a service operation, handler, request type, or state topic", b.Name)
				}
			} else if b.Service == "" || b.Operation == "" {
				return nil, fmt.Errorf("%s: service and operation are required", b.Name)
			}
			out := filepath.Join(filepath.Dir(path), target.Directory, "connect_"+strings.ToLower(b.Name)+"_gen.go")
			if _, exists := outputs[out]; exists {
				return nil, fmt.Errorf("duplicate output %s", out)
			}
			var source bytes.Buffer
			if err := tmpl.Execute(&source, struct {
				Package string
				binding
			}{target.Package, b}); err != nil {
				return nil, err
			}
			code, err := format.Source(source.Bytes())
			if err != nil {
				return nil, fmt.Errorf("format %s: %w", out, err)
			}
			outputs[out] = code
		}
	}
	return outputs, nil
}

func validPayloadID(id string) bool {
	if len(id) != 4 || id == "TEXT" {
		return false
	}
	for _, ch := range id {
		if ch < 0x21 || ch > 0x7e {
			return false
		}
	}
	return true
}
