// Package workspace resolves existing apix workspace data directories.
package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/apix/apix/internal/storage"
)

// WorkspaceType distinguishes a plain local directory from a Git-backed workspace.
type WorkspaceType string

const (
	TypeLocal WorkspaceType = "local"
	TypeGit   WorkspaceType = "git"
)

// AuthType selects how Git remote operations authenticate.
type AuthType string

const (
	AuthNone  AuthType = "none"
	AuthHTTPS AuthType = "https"
	AuthPAT   AuthType = "pat"
	AuthSSH   AuthType = "ssh"
)

const (
	registryFileName = "workspaces.json"
	DefaultID        = "default"
)

var ErrNotFound = errors.New("workspace not found")

// Workspace describes one isolated apix data directory.
type Workspace struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Type       WorkspaceType `json:"type"`
	Path       string        `json:"path"`
	RemoteURL  string        `json:"remoteUrl,omitempty"`
	Branch     string        `json:"branch,omitempty"`
	AuthType   AuthType      `json:"authType,omitempty"`
	Username   string        `json:"username,omitempty"`
	SSHKeyPath string        `json:"sshKeyPath,omitempty"`
	Default    bool          `json:"default,omitempty"`
	CreatedAt  time.Time     `json:"createdAt,omitzero"`
}

type registryFile struct {
	Version    int         `json:"version"`
	ActiveID   string      `json:"activeId"`
	Workspaces []Workspace `json:"workspaces"`
}

// Registry reads the list of workspaces and the active selection in baseDir.
// Backward compatibility: the default workspace always points to baseDir (which
// defaults to storage.Dir(), honoring APIX_HOME).
type Registry struct {
	baseDir    string
	activeID   string
	workspaces []Workspace
}

// OpenDefault opens the workspace registry in storage.Dir().
func OpenDefault() (*Registry, error) {
	dir, err := storage.Dir()
	if err != nil {
		return nil, err
	}
	return OpenRegistry(dir)
}

// OpenRegistry loads or initializes workspaces.json in baseDir.
func OpenRegistry(baseDir string) (*Registry, error) {
	if strings.TrimSpace(baseDir) == "" {
		return nil, errors.New("base directory is empty")
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absBase, 0o755); err != nil {
		return nil, err
	}
	r := &Registry{baseDir: absBase}
	var saved registryFile
	path := filepath.Join(absBase, registryFileName)
	if err := storage.ReadJSON(path, &saved); err == nil {
		r.activeID = saved.ActiveID
		r.workspaces = saved.Workspaces
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read workspaces registry: %w", err)
	}
	r.ensureDefault()
	return r, nil
}

func (r *Registry) ensureDefault() {
	hasDefault := false
	for i := range r.workspaces {
		if r.workspaces[i].ID == DefaultID || r.workspaces[i].Default {
			r.workspaces[i].ID = DefaultID
			r.workspaces[i].Default = true
			if r.workspaces[i].Path == "" {
				r.workspaces[i].Path = r.baseDir
			}
			if r.workspaces[i].Type == "" {
				r.workspaces[i].Type = TypeLocal
			}
			hasDefault = true
			break
		}
	}
	if !hasDefault {
		def := Workspace{
			ID:        DefaultID,
			Name:      "Default",
			Type:      TypeLocal,
			Path:      r.baseDir,
			Default:   true,
			CreatedAt: time.Now().UTC(),
		}
		r.workspaces = append([]Workspace{def}, r.workspaces...)
	}
	if r.activeID == "" || !r.hasIDLocked(r.activeID) {
		r.activeID = DefaultID
	}
}

func (r *Registry) hasIDLocked(id string) bool {
	for _, w := range r.workspaces {
		if w.ID == id {
			return true
		}
	}
	return false
}

// List returns a copy of all registered workspaces.
func (r *Registry) List() []Workspace {
	return slices.Clone(r.workspaces)
}

// Active returns the currently selected workspace.
func (r *Registry) Active() Workspace {
	for _, w := range r.workspaces {
		if w.ID == r.activeID {
			return w
		}
	}
	return r.workspaces[0]
}

// Get returns a workspace by ID.
func (r *Registry) Get(id string) (Workspace, bool) {
	for _, w := range r.workspaces {
		if w.ID == id {
			return w, true
		}
	}
	return Workspace{}, false
}

// ResolveDir resolves a workspace ID to its data directory. An empty id returns
// the active workspace's directory.
func (r *Registry) ResolveDir(id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return r.Active().Path, nil
	}
	ws, ok := r.Get(id)
	if !ok {
		return "", ErrNotFound
	}
	return ws.Path, nil
}
