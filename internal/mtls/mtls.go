// Package mtls manages host-matched client TLS certificates (mTLS) stored
// locally with 0600 permissions, isolated from collections and share exports.
package mtls

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
)

const filename = "certs.json"

// CertEntry configures a client certificate for mutual TLS matched by host[:port].
// CertPEM, KeyPEM, and CAPEM accept either inline PEM blocks or local file paths.
type CertEntry struct {
	ID      string `json:"id"`
	Host    string `json:"host"`
	Port    string `json:"port,omitempty"`
	CertPEM string `json:"certPem"`
	KeyPEM  string `json:"keyPem"`
	CAPEM   string `json:"caPem,omitempty"`
	Enabled bool   `json:"enabled"`
	Note    string `json:"note,omitempty"`
}

type fileFormat struct {
	Version int         `json:"version"`
	Certs   []CertEntry `json:"certs"`
}

// Store holds client certificate entries and persists them to disk.
type Store struct {
	mu    sync.RWMutex
	path  string
	certs []CertEntry
}

// Open loads client certificates from dir/certs.json.
func Open(dir string) (*Store, error) {
	path := filepath.Join(dir, filename)
	s := &Store{path: path}
	var data fileFormat
	if err := storage.ReadJSON(path, &data); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return s, err
		}
		return s, nil
	}
	s.certs = slices.Clone(data.Certs)
	return s, nil
}

// NewMemory creates an in-memory client certificate store for tests.
func NewMemory(initial ...CertEntry) *Store {
	return &Store{certs: slices.Clone(initial)}
}

// List returns a copy of all configured client certificates.
func (s *Store) List() []CertEntry {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.certs)
}

// Upsert validates and saves entry (assigning an ID if empty).
func (s *Store) Upsert(entry CertEntry) (CertEntry, error) {
	if s == nil {
		return entry, errors.New("mtls store is nil")
	}
	entry.Host = strings.TrimSpace(strings.ToLower(entry.Host))
	entry.Port = strings.TrimSpace(entry.Port)
	if err := Validate(entry); err != nil {
		return entry, err
	}
	if entry.ID == "" {
		entry.ID = storage.NewID()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := slices.Clone(s.certs)
	replaced := false
	for i := range cp {
		if cp[i].ID == entry.ID {
			cp[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		cp = append(cp, entry)
	}
	if err := s.persistLocked(cp); err != nil {
		return entry, err
	}
	s.certs = cp
	return entry, nil
}

// Delete removes the certificate entry with the given ID.
func (s *Store) Delete(id string) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := slices.DeleteFunc(slices.Clone(s.certs), func(e CertEntry) bool { return e.ID == id })
	if err := s.persistLocked(cp); err != nil {
		return err
	}
	s.certs = cp
	return nil
}

func (s *Store) persistLocked(certs []CertEntry) error {
	if s.path == "" {
		return nil
	}
	if err := storage.WriteJSON(s.path, fileFormat{Version: model.SchemaVersion, Certs: certs}); err != nil {
		return err
	}
	_ = os.Chmod(s.path, 0o600)
	return nil
}

// Validate checks that entry has a host and loadable certificate/key pair (and optional CA).
func Validate(entry CertEntry) error {
	if strings.TrimSpace(entry.Host) == "" {
		return errors.New("client certificate host is required")
	}
	_, err := loadKeyPair(entry.CertPEM, entry.KeyPEM)
	if err != nil {
		return err
	}
	if strings.TrimSpace(entry.CAPEM) != "" {
		caBytes, err := resolvePEM(entry.CAPEM)
		if err != nil {
			return fmt.Errorf("read CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caBytes) {
			return errors.New("invalid CA certificate PEM")
		}
	}
	return nil
}

// Match returns the highest-priority enabled certificate matching host and port.
// Priority: exact host+port > exact host+any port > wildcard host+port > wildcard host+any port.
func (s *Store) Match(host, port string) (CertEntry, bool) {
	if s == nil {
		return CertEntry{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return MatchEntries(s.certs, host, port)
}

// MatchEntries finds the best matching enabled certificate from entries.
func MatchEntries(entries []CertEntry, host, port string) (CertEntry, bool) {
	host = strings.TrimSpace(strings.ToLower(host))
	port = strings.TrimSpace(port)
	if port == "" {
		port = "443"
	}
	bestScore := 0
	var best CertEntry
	for _, e := range entries {
		if !e.Enabled {
			continue
		}
		pattern := strings.TrimSpace(strings.ToLower(e.Host))
		if pattern == "" {
			continue
		}
		hostScore := 0
		if pattern == host {
			hostScore = 20
		} else if strings.HasPrefix(pattern, "*.") {
			suffix := pattern[1:] // ".example.com"
			if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
				hostScore = 10
			}
		}
		if hostScore == 0 {
			continue
		}
		portScore := 0
		ep := strings.TrimSpace(e.Port)
		if ep == "" {
			portScore = 1
		} else if ep == port {
			portScore = 5
		} else {
			continue
		}
		if score := hostScore + portScore; score > bestScore {
			bestScore = score
			best = e
		}
	}
	return best, bestScore > 0
}

// ApplyToTLSConfig clones base and attaches the matching client certificate and optional CA.
// Returns (cfg, true, nil) when a matching certificate was applied.
func ApplyToTLSConfig(entries []CertEntry, base *tls.Config, host, port string) (*tls.Config, bool, error) {
	entry, ok := MatchEntries(entries, host, port)
	if !ok {
		return base, false, nil
	}
	pair, err := loadKeyPair(entry.CertPEM, entry.KeyPEM)
	if err != nil {
		return nil, false, fmt.Errorf("load client certificate for %s: %w", host, err)
	}
	var cfg *tls.Config
	if base != nil {
		cfg = base.Clone()
	} else {
		cfg = &tls.Config{}
	}
	cfg.Certificates = append(slices.Clone(cfg.Certificates), pair)
	if strings.TrimSpace(entry.CAPEM) != "" {
		caBytes, err := resolvePEM(entry.CAPEM)
		if err != nil {
			return nil, false, fmt.Errorf("load CA certificate for %s: %w", host, err)
		}
		var pool *x509.CertPool
		if cfg.RootCAs != nil {
			pool = cfg.RootCAs.Clone()
		} else if sys, sysErr := x509.SystemCertPool(); sysErr == nil && sys != nil {
			pool = sys
		} else {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(caBytes) {
			return nil, false, fmt.Errorf("invalid CA certificate PEM for %s", host)
		}
		cfg.RootCAs = pool
	}
	return cfg, true, nil
}

// ClientCertificateSelector returns a GetClientCertificate callback that picks
// a client certificate at each TLS handshake. CertificateRequestInfo exposes no
// host name, so selection follows the server's acceptable CA list: this lets a
// redirect to another host (or CA) present that host's certificate. Without an
// acceptable CA list it falls back to the initial target's matched entry.
func ClientCertificateSelector(entries []CertEntry, initialHost, initialPort string) func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
	loaded := make(map[string]*tls.Certificate)
	chainCAs := make(map[string][][]byte)
	var mu sync.Mutex
	load := func(entry CertEntry) (*tls.Certificate, error) {
		if pair, ok := loaded[entry.ID]; ok {
			return pair, nil
		}
		pair, err := loadKeyPair(entry.CertPEM, entry.KeyPEM)
		if err != nil {
			return nil, fmt.Errorf("load client certificate for %s: %w", entry.Host, err)
		}
		var cas [][]byte
		for index, der := range pair.Certificate {
			leaf, err := x509.ParseCertificate(der)
			if err != nil {
				return nil, fmt.Errorf("parse client certificate for %s: %w", entry.Host, err)
			}
			if index == 0 {
				pair.Leaf = leaf
			}
			cas = append(cas, leaf.RawSubject, leaf.RawIssuer)
		}
		loaded[entry.ID], chainCAs[entry.ID] = &pair, cas
		return &pair, nil
	}
	return func(info *tls.CertificateRequestInfo) (*tls.Certificate, error) {
		mu.Lock()
		defer mu.Unlock()
		if len(info.AcceptableCAs) > 0 {
			for _, entry := range entries {
				if !entry.Enabled {
					continue
				}
				pair, err := load(entry)
				if err != nil {
					return nil, err
				}
				for _, name := range chainCAs[entry.ID] {
					for _, ca := range info.AcceptableCAs {
						if bytes.Equal(name, ca) {
							return pair, nil
						}
					}
				}
			}
		}
		entry, ok := MatchEntries(entries, initialHost, initialPort)
		if !ok {
			// Servers that omit acceptable CAs give no hint; present the first
			// enabled certificate instead of none so mTLS redirects still work.
			for _, candidate := range entries {
				if candidate.Enabled {
					return load(candidate)
				}
			}
			return nil, nil
		}
		return load(entry)
	}
}

func loadKeyPair(certInput, keyInput string) (tls.Certificate, error) {
	certBytes, err := resolvePEM(certInput)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("read certificate: %w", err)
	}
	keyBytes, err := resolvePEM(keyInput)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("read private key: %w", err)
	}
	pair, err := tls.X509KeyPair(certBytes, keyBytes)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("invalid certificate/key pair: %w", err)
	}
	return pair, nil
}

func resolvePEM(input string) ([]byte, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return nil, errors.New("empty PEM or file path")
	}
	if strings.Contains(trimmed, "-----BEGIN ") {
		return []byte(trimmed), nil
	}
	return os.ReadFile(trimmed)
}
