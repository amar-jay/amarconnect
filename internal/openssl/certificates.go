// Package openssl creates Amarconnect peer certificates with OpenSSL.
package openssl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/amar-jay/amarconnect/internal/transport"
)

// CreatePeerCertificates creates a fresh CA and a certificate and key for each
// DNS identity. The first DNS label names the output pair. The CA signing key
// is used only during issuance and is removed with the temporary files.
func CreatePeerCertificates(ctx context.Context, out string, days int, identities []string) error {
	if out == "" || days <= 0 || len(identities) == 0 {
		return errors.New("an output directory, positive validity, and at least one DNS identity are required")
	}
	names := make(map[string]bool, len(identities))
	for _, identity := range identities {
		if !transport.ValidPeerIdentity(identity) {
			return fmt.Errorf("invalid peer DNS identity %q", identity)
		}
		name, _, _ := strings.Cut(identity, ".")
		if name == "ca" || names[name] {
			return fmt.Errorf("peer file name %q is reserved or used more than once", name)
		}
		names[name] = true
	}
	binary, err := exec.LookPath("openssl")
	if err != nil {
		return fmt.Errorf("OpenSSL is required: %w", err)
	}

	out, err = filepath.Abs(out)
	if err != nil {
		return err
	}
	if err := os.Mkdir(out, 0o700); err != nil {
		return fmt.Errorf("create new certificate directory: %w", err)
	}
	published := false
	defer func() {
		if !published {
			_ = os.Remove(out)
		}
	}()

	work, err := os.MkdirTemp(filepath.Dir(out), ".connectc-certs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	bundle := filepath.Join(work, "bundle")
	if err := os.Mkdir(bundle, 0o700); err != nil {
		return err
	}

	// Supply the request configuration so the host's defaults do not add
	// unexpected subjects or extensions to the issued certificates.
	config := filepath.Join(work, "req.cnf")
	if err := os.WriteFile(config, []byte("[req]\ndistinguished_name=dn\n[dn]\n"), 0o600); err != nil {
		return err
	}
	ca := filepath.Join(bundle, "ca.pem")
	caKey := filepath.Join(work, "ca.key")
	validity := strconv.Itoa(days)
	if err := run(ctx, binary, "create CA", "req", "-config", config, "-x509",
		"-newkey", "rsa:2048", "-noenc", "-sha256", "-days", validity,
		"-subj", "/CN=Amarconnect peer CA", "-keyout", caKey, "-out", ca,
		"-addext", "basicConstraints=critical,CA:TRUE,pathlen:0",
		"-addext", "keyUsage=critical,keyCertSign,cRLSign"); err != nil {
		return err
	}

	csr := filepath.Join(work, "peer.csr")
	extensions := filepath.Join(work, "peer.ext")
	serial := filepath.Join(work, "ca.srl")
	for _, identity := range identities {
		name, _, _ := strings.Cut(identity, ".")
		key := filepath.Join(bundle, name+".key")
		if err := run(ctx, binary, "create request for "+identity, "req", "-config", config, "-new",
			"-newkey", "rsa:2048", "-noenc", "-sha256", "-subj", "/CN="+name,
			"-keyout", key, "-out", csr); err != nil {
			return err
		}
		if err := os.Chmod(key, 0o600); err != nil {
			return err
		}
		ext := "basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage=serverAuth,clientAuth\nsubjectAltName=DNS:" + identity + "\n"
		if err := os.WriteFile(extensions, []byte(ext), 0o600); err != nil {
			return err
		}
		if err := run(ctx, binary, "sign "+identity, "x509", "-req", "-in", csr,
			"-CA", ca, "-CAkey", caKey, "-CAserial", serial, "-CAcreateserial",
			"-days", validity, "-sha256", "-extfile", extensions,
			"-out", filepath.Join(bundle, name+".pem")); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := publishBundle(bundle, out); err != nil {
		return fmt.Errorf("publish certificate bundle: %w", err)
	}
	published = true
	return nil
}

func publishBundle(bundle, out string) error {
	files, err := os.ReadDir(bundle)
	if err != nil {
		return err
	}
	for i, file := range files {
		name := file.Name()
		if err := os.Rename(filepath.Join(bundle, name), filepath.Join(out, name)); err != nil {
			for _, moved := range files[:i] {
				_ = os.Remove(filepath.Join(out, moved.Name()))
			}
			return err
		}
	}
	return nil
}

func run(ctx context.Context, binary, operation string, args ...string) error {
	output, err := exec.CommandContext(ctx, binary, args...).CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if details := strings.TrimSpace(string(output)); details != "" {
			return fmt.Errorf("%s: %w: %s", operation, err, details)
		}
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}
