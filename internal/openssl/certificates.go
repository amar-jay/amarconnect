// Package openssl creates Amarconnect peer certificates with OpenSSL.
package openssl

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amar-jay/amarconnect/internal/transport"
)

// CreatePeerCertificates creates a demo CA and a certificate/key pair for
// each DNS identity. The CA signing key is discarded after issuance.
func CreatePeerCertificates(ctx context.Context, out string, days int, identities []string) error {
	if out == "" || days <= 0 {
		return errors.New("an output directory and positive validity are required")
	}
	names, err := peerNames(identities)
	if err != nil {
		return err
	}
	binary, err := opensslBinary()
	if err != nil {
		return err
	}
	return createBundle(ctx, out, func(work, bundle string) error {
		config, err := writeRequestConfig(work)
		if err != nil {
			return err
		}
		ca := filepath.Join(bundle, "ca.pem")
		caKey := filepath.Join(work, "ca.key")
		if err := createCA(ctx, binary, config, ca, caKey, days); err != nil {
			return err
		}
		return issuePeers(ctx, binary, config, work, bundle, ca, caKey, filepath.Join(work, "ca.srl"), days, identities, names)
	})
}

// CreateCA creates a reusable signing CA in a new, owner-only directory.
func CreateCA(ctx context.Context, out string, days int) error {
	if out == "" || days <= 0 {
		return errors.New("an output directory and positive validity are required")
	}
	binary, err := opensslBinary()
	if err != nil {
		return err
	}
	return createBundle(ctx, out, func(work, bundle string) error {
		config, err := writeRequestConfig(work)
		if err != nil {
			return err
		}
		if err := createCA(ctx, binary, config, filepath.Join(bundle, "ca.pem"), filepath.Join(bundle, "ca.key"), days); err != nil {
			return err
		}
		return os.Chmod(filepath.Join(bundle, "ca.pem"), 0o644)
	})
}

// IssuePeerCertificates signs peer certificates using an existing CA directory.
// The directory contains ca.pem and ca.key; only ca.pem is copied to the bundle.
func IssuePeerCertificates(ctx context.Context, caDir, out string, days int, identities []string) error {
	if caDir == "" || out == "" || days <= 0 {
		return errors.New("a CA directory, output directory, and positive validity are required")
	}
	names, err := peerNames(identities)
	if err != nil {
		return err
	}
	binary, err := opensslBinary()
	if err != nil {
		return err
	}
	caDir, err = filepath.Abs(caDir)
	if err != nil {
		return err
	}
	ca := filepath.Join(caDir, "ca.pem")
	caKey := filepath.Join(caDir, "ca.key")
	if err := validateCA(ca, caKey, days); err != nil {
		return err
	}
	return createBundle(ctx, out, func(work, bundle string) error {
		config, err := writeRequestConfig(work)
		if err != nil {
			return err
		}
		caCert, err := os.ReadFile(ca)
		if err != nil {
			return fmt.Errorf("read CA certificate: %w", err)
		}
		if err := os.WriteFile(filepath.Join(bundle, "ca.pem"), caCert, 0o644); err != nil {
			return err
		}
		return issuePeers(ctx, binary, config, work, bundle, ca, caKey, filepath.Join(caDir, "ca.srl"), days, identities, names)
	})
}

func peerNames(identities []string) ([]string, error) {
	if len(identities) == 0 {
		return nil, errors.New("at least one DNS identity is required")
	}
	names := make([]string, len(identities))
	used := make(map[string]bool, len(identities))
	for i, identity := range identities {
		if !transport.ValidPeerIdentity(identity) {
			return nil, fmt.Errorf("invalid peer DNS identity %q", identity)
		}
		name, _, _ := strings.Cut(identity, ".")
		if name == "ca" || used[name] {
			return nil, fmt.Errorf("peer file name %q is reserved or used more than once", name)
		}
		names[i] = name
		used[name] = true
	}
	return names, nil
}

func opensslBinary() (string, error) {
	binary, err := exec.LookPath("openssl")
	if err != nil {
		return "", fmt.Errorf("OpenSSL is required: %w", err)
	}
	return binary, nil
}

func createBundle(ctx context.Context, out string, create func(work, bundle string) error) error {
	out, err := filepath.Abs(out)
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
	if err := create(work, bundle); err != nil {
		return err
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

func writeRequestConfig(work string) (string, error) {
	config := filepath.Join(work, "req.cnf")
	if err := os.WriteFile(config, []byte("[req]\ndistinguished_name=dn\n[dn]\n"), 0o600); err != nil {
		return "", err
	}
	return config, nil
}

func createCA(ctx context.Context, binary, config, certificate, key string, days int) error {
	if err := run(ctx, binary, "create CA", "req", "-config", config, "-x509",
		"-newkey", "rsa:2048", "-noenc", "-sha256", "-days", strconv.Itoa(days),
		"-subj", "/CN=Amarconnect peer CA", "-keyout", key, "-out", certificate,
		"-addext", "basicConstraints=critical,CA:TRUE,pathlen:0",
		"-addext", "keyUsage=critical,keyCertSign,cRLSign"); err != nil {
		return err
	}
	return os.Chmod(key, 0o600)
}

func issuePeers(ctx context.Context, binary, config, work, bundle, ca, caKey, serial string, days int, identities, names []string) error {
	csr := filepath.Join(work, "peer.csr")
	extensions := filepath.Join(work, "peer.ext")
	validity := strconv.Itoa(days)
	for i, identity := range identities {
		name := names[i]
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
	return os.Chmod(serial, 0o600)
}

func validateCA(certificate, key string, days int) error {
	info, err := os.Stat(key)
	if err != nil {
		return fmt.Errorf("read CA signing key: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("CA signing key %q must not be accessible to group or others (chmod 600)", key)
	}
	pair, err := tls.LoadX509KeyPair(certificate, key)
	if err != nil {
		return fmt.Errorf("load CA certificate and signing key: %w", err)
	}
	ca, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return fmt.Errorf("parse CA certificate: %w", err)
	}
	if !ca.IsCA || !ca.BasicConstraintsValid || ca.KeyUsage&x509.KeyUsageCertSign == 0 {
		return errors.New("CA certificate must permit certificate signing")
	}
	now := time.Now()
	if now.Before(ca.NotBefore) || now.After(ca.NotAfter) {
		return errors.New("CA certificate is outside its validity period")
	}
	if days > int(ca.NotAfter.Sub(now)/(24*time.Hour)) {
		return errors.New("peer certificate validity cannot exceed the CA certificate's remaining validity")
	}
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
