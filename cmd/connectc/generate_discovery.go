package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed reflection.fbs
var flatBuffersReflectionSchema []byte

type reflectedSchema struct {
	Objects   []reflectedObject `json:"objects"`
	RootTable *reflectedObject  `json:"root_table"`
}

type reflectedObject struct {
	Name            string               `json:"name"`
	Attributes      []reflectedAttribute `json:"attributes"`
	DeclarationFile string               `json:"declaration_file"`
}

type reflectedAttribute struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func discover(ctx context.Context, dir, flatc string) ([]target, bool, error) {
	bindings, err := discoverSchemaBindings(ctx, dir, flatc)
	if err != nil {
		return nil, false, err
	}
	if len(bindings) == 0 {
		return nil, false, nil
	}
	module, err := projectImport(dir)
	if err != nil {
		return nil, false, err
	}
	daemons, err := projectDaemons(dir)
	if err != nil {
		return nil, false, err
	}
	var targets []target
	for _, daemon := range daemons {
		t := target{Directory: daemon, Package: "main"}
		for _, binding := range bindings {
			b := binding
			b.Import = module + "/gen/" + b.Import
			b.Handler = b.Service != "" && daemon == b.Service+"d"
			t.Bindings = append(t.Bindings, b)
		}
		targets = append(targets, t)
	}
	return targets, true, nil
}

// projectDaemons lists direct child directories ending in "d" whose main.go
// declares package main, in directory order.
func projectDaemons(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var daemons []string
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
		if file.Name.Name == "main" {
			daemons = append(daemons, entry.Name())
		}
	}
	return daemons, nil
}

func discoverSchemaBindings(ctx context.Context, dir, flatc string) (bindings []binding, returnErr error) {
	schemas, err := filepath.Glob(filepath.Join(dir, "schema", "*.fbs"))
	if err != nil {
		return nil, err
	}
	if len(schemas) == 0 {
		return nil, nil
	}
	tempDir, err := os.MkdirTemp("", "connectc-schema-")
	if err != nil {
		return nil, fmt.Errorf("create schema reflection directory: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(tempDir); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("remove schema reflection directory: %w", err))
		}
	}()

	reflectionPath := filepath.Join(tempDir, "reflection.fbs")
	if err := os.WriteFile(reflectionPath, flatBuffersReflectionSchema, 0600); err != nil {
		return nil, fmt.Errorf("write FlatBuffers reflection schema: %w", err)
	}
	binaryDir := filepath.Join(tempDir, "binary")
	jsonDir := filepath.Join(tempDir, "json")
	if err := os.Mkdir(binaryDir, 0700); err != nil {
		return nil, err
	}
	if err := os.Mkdir(jsonDir, 0700); err != nil {
		return nil, err
	}

	schemaDir := filepath.Join(dir, "schema")
	for _, schemaPath := range schemas {
		relative, err := filepath.Rel(dir, schemaPath)
		if err != nil {
			return nil, err
		}
		args := []string{"--binary", "--schema", "--bfbs-builtins", "-I", schemaDir, "-o", binaryDir, relative}
		if _, err := runTool(ctx, dir, flatc, args...); err != nil {
			return nil, fmt.Errorf("parse schema %s: %w", relative, err)
		}
		bfbsPath := filepath.Join(binaryDir, strings.TrimSuffix(filepath.Base(schemaPath), filepath.Ext(schemaPath))+".bfbs")
		args = []string{"--json", "--strict-json", "--defaults-json", "-o", jsonDir, reflectionPath, "--", bfbsPath}
		if _, err := runTool(ctx, dir, flatc, args...); err != nil {
			return nil, fmt.Errorf("read schema reflection for %s: %w", relative, err)
		}
		reflectionJSON := filepath.Join(jsonDir, strings.TrimSuffix(filepath.Base(schemaPath), filepath.Ext(schemaPath))+".json")
		data, err := os.ReadFile(reflectionJSON)
		if err != nil {
			return nil, fmt.Errorf("read schema reflection for %s: %w", relative, err)
		}
		var schema reflectedSchema
		if err := json.Unmarshal(data, &schema); err != nil {
			return nil, fmt.Errorf("decode schema reflection for %s: %w", relative, err)
		}
		binding, err := messagingBinding(schema, filepath.Base(schemaPath))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", relative, err)
		}
		if binding != nil {
			bindings = append(bindings, *binding)
		}
	}
	return bindings, nil
}

func messagingBinding(schema reflectedSchema, filename string) (*binding, error) {
	var nonRootAttributes []reflectedAttribute
	for _, object := range schema.Objects {
		if filepath.Base(strings.TrimPrefix(object.DeclarationFile, "//")) == filename && object.Name != rootName(schema.RootTable) {
			nonRootAttributes = append(nonRootAttributes, connectAttributes(object.Attributes)...)
		}
	}
	if len(nonRootAttributes) != 0 {
		return nil, fmt.Errorf("messaging attributes require a namespaced root table")
	}
	if schema.RootTable == nil {
		return nil, nil
	}
	attributes := connectAttributes(schema.RootTable.Attributes)
	if len(attributes) == 0 {
		return nil, nil
	}
	rootType := strings.TrimPrefix(schema.RootTable.Name, ".")
	namespaceEnd := strings.LastIndex(rootType, ".")
	if namespaceEnd <= 0 || namespaceEnd == len(rootType)-1 {
		return nil, fmt.Errorf("messaging attributes require a namespaced root table")
	}
	namespace, typeName := rootType[:namespaceEnd], rootType[namespaceEnd+1:]

	values := make(map[string]string, len(attributes))
	for _, attribute := range attributes {
		switch attribute.Key {
		case "connect_name", "connect_call", "connect_topic", "connect_request", "connect_request_id", "connect_state":
			if _, exists := values[attribute.Key]; exists {
				return nil, fmt.Errorf("duplicate %s", attribute.Key)
			}
			values[attribute.Key] = attribute.Value
		default:
			return nil, fmt.Errorf("unknown attribute %s", attribute.Key)
		}
	}

	result := &binding{
		Name:        values["connect_name"],
		Type:        typeName,
		RequestType: values["connect_request"],
		RequestID:   values["connect_request_id"],
		StateTopic:  values["connect_state"],
		Import:      strings.ReplaceAll(namespace, ".", "/"),
		Topic:       values["connect_topic"],
	}
	if call, ok := values["connect_call"]; ok {
		result.Service, result.Operation, _ = strings.Cut(call, ".")
		if result.Service == "" || result.Operation == "" || result.Topic != "" {
			return nil, fmt.Errorf("expected a service.operation call or a topic")
		}
	}
	return result, nil
}

func connectAttributes(attributes []reflectedAttribute) []reflectedAttribute {
	var result []reflectedAttribute
	for _, attribute := range attributes {
		if strings.HasPrefix(attribute.Key, "connect_") {
			result = append(result, attribute)
		}
	}
	return result
}

func rootName(root *reflectedObject) string {
	if root == nil {
		return ""
	}
	return root.Name
}

var modulePattern = regexp.MustCompile(`(?m)^\s*module\s+("[^"]+"|[^\s]+)`)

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
