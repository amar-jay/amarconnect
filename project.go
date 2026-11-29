package amarconnect

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
)

// ProjectSockets contains the broker and service endpoints in project.toml.
type ProjectSockets struct {
	Socket   string            `toml:"socket"`
	Services map[string]string `toml:"services"`
}

// DefaultProjectSockets returns the socket settings used when none are specified.
func DefaultProjectSockets() ProjectSockets {
	return ProjectSockets{Socket: "/tmp/connectd.sock"}
}

// LoadProjectSockets reads the socket settings from a project configuration.
func LoadProjectSockets(path string) (ProjectSockets, error) {
	sockets := DefaultProjectSockets()
	f, err := os.Open(path)
	if err != nil {
		return ProjectSockets{}, err
	}
	defer f.Close()
	if err := toml.NewDecoder(f).Decode(&sockets); err != nil {
		return ProjectSockets{}, fmt.Errorf("decode %q: %w", path, err)
	}
	if err := sockets.Validate(); err != nil {
		return ProjectSockets{}, fmt.Errorf("config %q: %w", path, err)
	}
	return sockets, nil
}

// Validate checks the broker and service socket paths.
func (s ProjectSockets) Validate() error {
	if s.Socket == "" {
		return fmt.Errorf("socket must not be empty")
	}
	for name, path := range s.Services {
		if name == "" || !filepath.IsAbs(path) {
			return fmt.Errorf("service %q must have a nonempty name and an absolute socket path", name)
		}
	}
	return nil
}

// ServiceSocket returns the configured Unix socket for a named local service.
func (s ProjectSockets) ServiceSocket(name string) (string, error) {
	path, ok := s.Services[name]
	if !ok {
		return "", fmt.Errorf("service %q is missing from [services]", name)
	}
	return path, nil
}
