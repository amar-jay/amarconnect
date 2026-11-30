package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"tailscale.com/types/key"
)

func createNodeKey(path string) (key.NodePublic, error) {
	node := key.NewNode()
	data, err := node.MarshalText()
	if err != nil {
		return key.NodePublic{}, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return key.NodePublic{}, fmt.Errorf("create DERP key: %w", err)
	}
	_, writeErr := f.Write(append(data, '\n'))
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return key.NodePublic{}, fmt.Errorf("write DERP key: %w", err)
	}
	return node.Public(), nil
}

func readNodeKey(path string) (key.NodePrivate, error) {
	var node key.NodePrivate
	data, err := readPrivateKeyFile(path)
	if err != nil {
		return node, err
	}
	if err := node.UnmarshalText(bytes.TrimSpace(data)); err != nil || node.IsZero() {
		return node, fmt.Errorf("invalid private DERP key")
	}
	return node, nil
}

func readPrivateKeyFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > 1024 {
		return nil, fmt.Errorf("expected a private key file (0600 or stricter)")
	}
	return io.ReadAll(io.LimitReader(f, 1024))
}
