package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func generate(ctx context.Context, path string, required bool) (returnErr error) {
	absConfigPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	projectDir := filepath.Dir(absConfigPath)
	schemas, err := projectSchemas(projectDir)
	if err != nil {
		return err
	}
	flatc := ""
	if len(schemas) != 0 {
		flatc, err = flatcPath(projectDir)
		if err != nil {
			return err
		}
	}

	outputs, err := generatedBindings(ctx, absConfigPath, required, false, flatc)
	if err != nil {
		return err
	}
	if len(schemas) != 0 {
		tempDir, err := os.MkdirTemp(projectDir, ".connectc-generate-")
		if err != nil {
			return err
		}
		defer func() {
			if err := os.RemoveAll(tempDir); err != nil {
				returnErr = errors.Join(returnErr, fmt.Errorf("remove generation directory: %w", err))
			}
		}()
		flatbufferDir := filepath.Join(tempDir, "flatbuffers")
		if err := os.Mkdir(flatbufferDir, 0700); err != nil {
			return err
		}
		if err := compileFlatbufferGo(ctx, projectDir, schemas, flatc, flatbufferDir); err != nil {
			return err
		}
		flatbufferOutputs, err := generatedFlatbufferFiles(flatbufferDir, projectDir)
		if err != nil {
			return err
		}
		for generatedPath, code := range flatbufferOutputs {
			if _, exists := outputs[generatedPath]; exists {
				return fmt.Errorf("duplicate generated output %s", generatedPath)
			}
			outputs[generatedPath] = code
		}
	}
	if err := writeGeneratedFiles(outputs); err != nil {
		return err
	}
	return nil
}
