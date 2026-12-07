// Package cookies implements a persistent, domain-scoped HTTP cookie jar
// backing both the GUI Cookie Manager and pm.cookies.jar() script API.
package cookies

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
)

const filename = "cookies.json"

type fileFormat struct {
	Version int            `json:"version"`
	Cookies []model.Cookie `json:"cookies"`
}

// Store holds persistent cookies and implements http.CookieJar.
type Store struct {
	mu      sync.RWMutex
	path    string
	cookies []model.Cookie
}

var _ http.CookieJar = (*Store)(nil)

// Open loads persistent cookies from dir/cookies.json.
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
	s.cookies = slices.Clone(data.Cookies)
	return s, nil
}

// NewMemory creates an in-memory cookie store for tests.
func NewMemory(initial ...model.Cookie) *Store {
	return &Store{cookies: slices.Clone(initial)}
}

// List returns all non-expired stored cookies sorted by domain, path, name.
func (s *Store) List() []model.Cookie {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	now := time.Now()
	var out []model.Cookie
	for _, c := range s.cookies {
		if !isExpired(c, now) {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Domain != out[j].Domain {
			return out[i].Domain < out[j].Domain
		}
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Domains returns the sorted distinct domains currently in the store.
func (s *Store) Domains() []string {
	list := s.List()
	seen := make(map[string]bool)
	var domains []string
	for _, c := range list {
		if !seen[c.Domain] {
			seen[c.Domain] = true
			domains = append(domains, c.Domain)
		}
	}
	sort.Strings(domains)
	return domains
}

// Upsert inserts or replaces a cookie matched by (Domain, Path, Name).
func (s *Store) Upsert(c model.Cookie) error {
	if s == nil {
		return nil
	}
	c.Domain = normalizeDomain(c.Domain)
	c.Name = strings.TrimSpace(c.Name)
	if c.Domain == "" || c.Name == "" {
		return errors.New("cookie domain and name are required")
	}
	if c.Path == "" {
		c.Path = "/"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := s.upsertLocked(slices.Clone(s.cookies), c, time.Now())
	if err := s.persistLocked(cp); err != nil {
		return err
	}
	s.cookies = cp
	return nil
}

// Delete removes the cookie matching (domain, path, name).
func (s *Store) Delete(domain, path, name string) error {
	if s == nil {
		return nil
	}
	domain = normalizeDomain(domain)
	if path == "" {
		path = "/"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := slices.DeleteFunc(slices.Clone(s.cookies), func(c model.Cookie) bool {
		return normalizeDomain(c.Domain) == domain && normalizePath(c.Path) == path && c.Name == name
	})
	if err := s.persistLocked(cp); err != nil {
		return err
	}
	s.cookies = cp
	return nil
}

// ClearDomain removes all cookies belonging to domain.
func (s *Store) ClearDomain(domain string) error {
	if s == nil {
		return nil
	}
	domain = normalizeDomain(domain)
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := slices.DeleteFunc(slices.Clone(s.cookies), func(c model.Cookie) bool {
		return normalizeDomain(c.Domain) == domain
	})
	if err := s.persistLocked(cp); err != nil {
		return err
	}
	s.cookies = cp
	return nil
}

// ClearAll removes every cookie from the store.
func (s *Store) ClearAll() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.persistLocked(nil); err != nil {
		return err
	}
	s.cookies = nil
	return nil
}

// SetCookies implements http.CookieJar.
func (s *Store) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if s == nil || u == nil || len(cookies) == 0 {
		return
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := slices.Clone(s.cookies)
	for _, hc := range cookies {
		if hc.Name == "" {
			continue
		}
		domain := normalizeDomain(hc.Domain)
		if domain == "" {
			domain = host
		} else if !domainMatches(host, domain) {
			continue
		}
		path := hc.Path
		if path == "" || !strings.HasPrefix(path, "/") {
			path = defaultPath(u.Path)
		}
		expires := hc.Expires
		if hc.MaxAge < 0 {
			// Delete matching cookie.
			cp = slices.DeleteFunc(cp, func(c model.Cookie) bool {
				return normalizeDomain(c.Domain) == domain && normalizePath(c.Path) == path && c.Name == hc.Name
			})
			continue
		}
		if hc.MaxAge > 0 {
			expires = now.Add(time.Duration(hc.MaxAge) * time.Second)
		}
		sameSite := ""
		switch hc.SameSite {
		case http.SameSiteLaxMode:
			sameSite = "Lax"
		case http.SameSiteStrictMode:
			sameSite = "Strict"
		case http.SameSiteNoneMode:
			sameSite = "None"
		}
		mc := model.Cookie{
			Name:     hc.Name,
			Value:    hc.Value,
			Domain:   domain,
			Path:     path,
			Expires:  expires,
			MaxAge:   hc.MaxAge,
			HTTPOnly: hc.HttpOnly,
			Secure:   hc.Secure,
			SameSite: sameSite,
		}
		cp = s.upsertLocked(cp, mc, now)
	}
	_ = s.persistLocked(cp)
	s.cookies = cp
}

// Cookies implements http.CookieJar.
func (s *Store) Cookies(u *url.URL) []*http.Cookie {
	if s == nil || u == nil {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil
	}
	isHTTPS := strings.EqualFold(u.Scheme, "https")
	reqPath := u.Path
	if reqPath == "" {
		reqPath = "/"
	}
	now := time.Now()
	s.mu.RLock()
	defer s.mu.RUnlock()
	var matched []model.Cookie
	for _, c := range s.cookies {
		if isExpired(c, now) {
			continue
		}
		if c.Secure && !isHTTPS {
			continue
		}
		if !domainMatches(host, normalizeDomain(c.Domain)) {
			continue
		}
		if !pathMatches(reqPath, normalizePath(c.Path)) {
			continue
		}
		matched = append(matched, c)
	}
	sort.Slice(matched, func(i, j int) bool {
		return len(matched[i].Path) > len(matched[j].Path)
	})
	out := make([]*http.Cookie, 0, len(matched))
	for _, c := range matched {
		out = append(out, &http.Cookie{Name: c.Name, Value: c.Value})
	}
	return out
}

func (s *Store) upsertLocked(list []model.Cookie, c model.Cookie, now time.Time) []model.Cookie {
	if isExpired(c, now) {
		return slices.DeleteFunc(list, func(existing model.Cookie) bool {
			return normalizeDomain(existing.Domain) == c.Domain && normalizePath(existing.Path) == c.Path && existing.Name == c.Name
		})
	}
	for i := range list {
		if normalizeDomain(list[i].Domain) == c.Domain && normalizePath(list[i].Path) == c.Path && list[i].Name == c.Name {
			list[i] = c
			return list
		}
	}
	return append(list, c)
}

func (s *Store) persistLocked(list []model.Cookie) error {
	if s.path == "" {
		return nil
	}
	return storage.WriteJSON(s.path, fileFormat{Version: model.SchemaVersion, Cookies: list})
}

func isExpired(c model.Cookie, now time.Time) bool {
	if c.MaxAge < 0 {
		return true
	}
	return !c.Expires.IsZero() && !c.Expires.After(now)
}

func normalizeDomain(d string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(d)), ".")
}

func normalizePath(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

func defaultPath(reqPath string) string {
	if reqPath == "" || !strings.HasPrefix(reqPath, "/") {
		return "/"
	}
	if idx := strings.LastIndex(reqPath, "/"); idx > 0 {
		return reqPath[:idx]
	}
	return "/"
}

func domainMatches(host, domain string) bool {
	if host == domain {
		return true
	}
	return strings.HasSuffix(host, "."+domain)
}

func pathMatches(reqPath, cookiePath string) bool {
	if reqPath == cookiePath {
		return true
	}
	if strings.HasPrefix(reqPath, cookiePath) {
		if strings.HasSuffix(cookiePath, "/") {
			return true
		}
		if len(reqPath) > len(cookiePath) && reqPath[len(cookiePath)] == '/' {
			return true
		}
	}
	return false
}
