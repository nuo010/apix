// Package mockserver implements apix's built-in self-hosted HTTP Mock Server,
// including route matching, multi-example selection, Code Mock JS scripting,
// bounded call logs, and JSON persistence.
package mockserver

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
)

const (
	storeFileName     = "mock_servers.json"
	DefaultLogLimit   = 200
	MaxDelayMs        = 30000
	HeaderAPIKey      = "x-api-key"
	HeaderResponseID  = "x-mock-response-id"
	HeaderResponseNam = "x-mock-response-name"
	HeaderResponseCod = "x-mock-response-code"
	HeaderResponseDel = "x-mock-response-delay"
	HeaderSessionID   = "x-mock-session-id"

	// SourceCollection marks a route projected from a linked collection.
	// Manual routes leave Source empty.
	SourceCollection = "collection"
)

var (
	ErrNotFound     = errors.New("mock server not found")
	ErrInvalidName  = errors.New("mock server name must not be empty")
	ErrAlreadyRun   = errors.New("mock server already running")
	ErrNotRunning   = errors.New("mock server is not running")
	ErrUnauthorized = errors.New("invalid or missing x-api-key")
)

// ServerConfig persists one Mock Server definition.
type ServerConfig struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Host           string   `json:"host"`
	Port           int      `json:"port"`
	APIKey         string   `json:"apiKey,omitempty"`
	CORSEnabled    bool     `json:"corsEnabled,omitempty"`
	DefaultDelayMs int      `json:"defaultDelayMs,omitempty"`
	CollectionIDs  []string `json:"collectionIds,omitempty"`
	GlobalScript   string   `json:"globalScript,omitempty"`
	Routes         []Route  `json:"routes,omitempty"`
}

// Route defines one standalone mock endpoint.
type Route struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Method       string            `json:"method"`
	Path         string            `json:"path"`
	Source       string            `json:"source,omitempty"`
	MatchQuery   []model.KV        `json:"matchQuery,omitempty"`
	MatchHeaders []model.KV        `json:"matchHeaders,omitempty"`
	MatchBody    string            `json:"matchBody,omitempty"`
	Examples     []ResponseExample `json:"examples,omitempty"`
	Script       string            `json:"script,omitempty"`
	Disabled     bool              `json:"disabled,omitempty"`
}

// ResponseExample is one selectable response payload for a Route.
type ResponseExample struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	StatusCode int        `json:"statusCode"`
	Headers    []model.KV `json:"headers,omitempty"`
	Body       string     `json:"body,omitempty"`
	DelayMs    int        `json:"delayMs,omitempty"`
	Default    bool       `json:"default,omitempty"`
}

// CallLogEntry records one handled HTTP request in a bounded ring buffer.
type CallLogEntry struct {
	ID         string    `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	ServerID   string    `json:"serverId"`
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	Query      string    `json:"query,omitempty"`
	StatusCode int       `json:"statusCode"`
	DurationMs int64     `json:"durationMs"`
	RouteName  string    `json:"routeName,omitempty"`
	Matched    bool      `json:"matched"`
	SessionID  string    `json:"sessionId,omitempty"`
	Error      string    `json:"error,omitempty"`
}

// Clone returns a deep copy of ServerConfig.
func (c ServerConfig) Clone() ServerConfig {
	c.CollectionIDs = slices.Clone(c.CollectionIDs)
	routes := make([]Route, len(c.Routes))
	for i, r := range c.Routes {
		r.MatchQuery = slices.Clone(r.MatchQuery)
		r.MatchHeaders = slices.Clone(r.MatchHeaders)
		examples := make([]ResponseExample, len(r.Examples))
		for j, ex := range r.Examples {
			ex.Headers = slices.Clone(ex.Headers)
			examples[j] = ex
		}
		r.Examples = examples
		routes[i] = r
	}
	c.Routes = routes
	return c
}

// DefaultServerConfig returns a ready-to-edit server configuration.
func DefaultServerConfig(name string) ServerConfig {
	return ServerConfig{
		ID:          storage.NewID(),
		Name:        name,
		Host:        "127.0.0.1",
		Port:        8088,
		CORSEnabled: true,
		Routes: []Route{
			{
				ID:     storage.NewID(),
				Name:   "Health check",
				Method: "GET",
				Path:   "/health",
				Examples: []ResponseExample{
					{
						ID:         storage.NewID(),
						Name:       "OK",
						StatusCode: 200,
						Headers:    []model.KV{{Key: "Content-Type", Value: "application/json"}},
						Body:       `{"status":"ok"}`,
						Default:    true,
					},
				},
			},
		},
	}
}

type storeFile struct {
	Version int            `json:"version"`
	Servers []ServerConfig `json:"servers"`
}

// Store persists mock server configs in <dir>/mock_servers.json.
type Store struct {
	mu      sync.RWMutex
	path    string
	servers []ServerConfig
}

// OpenStore opens or initializes mock_servers.json in dir.
func OpenStore(dir string) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("mock store directory is empty")
	}
	path := filepath.Join(dir, storeFileName)
	s := &Store{path: path}
	var saved storeFile
	if err := storage.ReadJSON(path, &saved); err == nil {
		s.servers = saved.Servers
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

// List returns deep copies of all saved server configs.
func (s *Store) List() []ServerConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ServerConfig, len(s.servers))
	for i, cfg := range s.servers {
		out[i] = cfg.Clone()
	}
	return out
}

// Get returns a server config by ID or name.
func (s *Store) Get(idOrName string) (ServerConfig, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, cfg := range s.servers {
		if cfg.ID == idOrName || strings.EqualFold(cfg.Name, idOrName) {
			return cfg.Clone(), true
		}
	}
	return ServerConfig{}, false
}

// Save creates or updates a server config and persists to disk.
func (s *Store) Save(cfg ServerConfig) (ServerConfig, error) {
	cfg.Name = strings.TrimSpace(cfg.Name)
	if cfg.Name == "" {
		return ServerConfig{}, ErrInvalidName
	}
	if cfg.ID == "" {
		cfg.ID = storage.NewID()
	}
	if strings.TrimSpace(cfg.Host) == "" {
		cfg.Host = "127.0.0.1"
	}
	cfg = cfg.Clone()
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := false
	for i := range s.servers {
		if s.servers[i].ID == cfg.ID {
			s.servers[i] = cfg
			updated = true
			break
		}
	}
	if !updated {
		s.servers = append(s.servers, cfg)
	}
	if err := s.persistLocked(); err != nil {
		return ServerConfig{}, err
	}
	return cfg.Clone(), nil
}

// Delete removes a server config by ID.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, cfg := range s.servers {
		if cfg.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	s.servers = append(s.servers[:idx], s.servers[idx+1:]...)
	return s.persistLocked()
}

func (s *Store) persistLocked() error {
	return storage.WriteJSON(s.path, storeFile{Version: 1, Servers: s.servers})
}
