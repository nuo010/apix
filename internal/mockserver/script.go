package mockserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/robertkrimen/otto"
)

// DefaultScriptTimeout bounds Code Mock JS execution.
const DefaultScriptTimeout = 2 * time.Second

// ErrScriptTimeout is returned when a Code Mock script exceeds its time budget.
var ErrScriptTimeout = errors.New("mock script timed out")

type scriptTimeoutSignal struct{}

// sessionStore holds in-memory pm.state keyed by session ID.
type sessionStore struct {
	mu       sync.RWMutex
	sessions map[string]map[string]any
}

func newSessionStore() *sessionStore {
	return &sessionStore{sessions: make(map[string]map[string]any)}
}

func (s *sessionStore) get(sessionID, key string) (any, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m := s.sessions[sessionID]
	if m == nil {
		return nil, false
	}
	v, ok := m[key]
	return v, ok
}

func (s *sessionStore) set(sessionID, key string, val any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions[sessionID] == nil {
		s.sessions[sessionID] = make(map[string]any)
	}
	s.sessions[sessionID][key] = val
}

func (s *sessionStore) del(sessionID, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := s.sessions[sessionID]; m != nil {
		delete(m, key)
	}
}

func (s *sessionStore) clear(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, sessionID)
}

// StateEntry is one pm.state value visible on the state page.
type StateEntry struct {
	SessionID string
	Key       string
	Value     string
}

func (s *sessionStore) list() []StateEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]StateEntry, 0)
	for sessionID, values := range s.sessions {
		for key, value := range values {
			out = append(out, StateEntry{SessionID: sessionID, Key: key, Value: formatStateValue(value)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SessionID != out[j].SessionID {
			return out[i].SessionID < out[j].SessionID
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func formatStateValue(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

type mockScriptInput struct {
	Method     string
	Path       string
	Body       string
	Headers    http.Header
	Query      map[string][]string
	PathParams map[string]string
	SessionID  string
}

type mockScriptResponse struct {
	StatusCode int
	Headers    http.Header
	Body       string
	DelayMs    int
	DelaySet   bool
}

const mockAPISource = `
var pm = {
  request: {
    method: __mockHost.method,
    path: __mockHost.path,
    body: __mockHost.body,
    header: function(name) { return __mockHost.header(String(name)); },
    query: function(name) { return __mockHost.query(String(name)); },
    pathVariable: function(name) { return __mockHost.pathVariable(String(name)); }
  },
  response: {
    setStatusCode: function(code) { __mockHost.setStatusCode(Number(code)); },
    setHeader: function(name, value) { __mockHost.setHeader(String(name), String(value)); },
    setBody: function(body) {
      if (typeof body === "object" && body !== null) {
        __mockHost.setBody(JSON.stringify(body));
      } else {
        __mockHost.setBody(String(body));
      }
    },
    setDelayMs: function(ms) { __mockHost.setDelayMs(Number(ms)); }
  },
  state: {
    get: function(key) { return __mockHost.stateGet(String(key)); },
    set: function(key, value) { __mockHost.stateSet(String(key), value); },
    delete: function(key) { __mockHost.stateDelete(String(key)); },
    clear: function() { __mockHost.stateClear(); }
  }
};
`

var mockAPIProgram = func() *otto.Script {
	prog, err := otto.New().Compile("apix-mock-api.js", mockAPISource)
	if err != nil {
		panic(err)
	}
	return prog
}()

func runCodeMock(src string, in mockScriptInput, resp *mockScriptResponse, state *sessionStore, timeout time.Duration) (err error) {
	if strings.TrimSpace(src) == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = DefaultScriptTimeout
	}
	sessionID := in.SessionID
	if sessionID == "" {
		sessionID = "default"
	}

	vm := otto.New()
	host := map[string]any{
		"method": in.Method,
		"path":   in.Path,
		"body":   in.Body,
		"header": func(name string) otto.Value {
			if vals := in.Headers.Values(name); len(vals) > 0 {
				v, _ := otto.ToValue(vals[0])
				return v
			}
			return otto.UndefinedValue()
		},
		"query": func(name string) otto.Value {
			if vals, ok := in.Query[name]; ok && len(vals) > 0 {
				v, _ := otto.ToValue(vals[0])
				return v
			}
			return otto.UndefinedValue()
		},
		"pathVariable": func(name string) otto.Value {
			if v, ok := in.PathParams[name]; ok {
				ov, _ := otto.ToValue(v)
				return ov
			}
			return otto.UndefinedValue()
		},
		"setStatusCode": func(code int) {
			if code >= 100 && code <= 599 {
				resp.StatusCode = code
			}
		},
		"setHeader": func(name, value string) {
			if strings.TrimSpace(name) != "" {
				resp.Headers.Set(name, value)
			}
		},
		"setBody": func(body string) {
			resp.Body = body
		},
		"setDelayMs": func(ms int) {
			if ms < 0 {
				ms = 0
			}
			if ms > MaxDelayMs {
				ms = MaxDelayMs
			}
			resp.DelayMs = ms
			resp.DelaySet = true
		},
		"stateGet": func(key string) otto.Value {
			v, ok := state.get(sessionID, key)
			if !ok {
				return otto.UndefinedValue()
			}
			ov, err := vm.ToValue(v)
			if err != nil {
				return otto.UndefinedValue()
			}
			return ov
		},
		"stateSet": func(call otto.FunctionCall) otto.Value {
			key := call.Argument(0).String()
			exported, _ := call.Argument(1).Export()
			// Round-trip through JSON to prevent retaining JS VM references across calls.
			if b, jerr := json.Marshal(exported); jerr == nil {
				var clean any
				if json.Unmarshal(b, &clean) == nil {
					exported = clean
				}
			}
			state.set(sessionID, key, exported)
			return otto.UndefinedValue()
		},
		"stateDelete": func(key string) {
			state.del(sessionID, key)
		},
		"stateClear": func() {
			state.clear(sessionID)
		},
	}
	if err := vm.Set("__mockHost", host); err != nil {
		return err
	}

	expired := false
	defer func() {
		if caught := recover(); caught != nil {
			if _, ok := caught.(scriptTimeoutSignal); ok {
				err = ErrScriptTimeout
			} else {
				panic(caught)
			}
		}
		if expired {
			err = ErrScriptTimeout
		}
	}()

	interrupt := make(chan func(), 1)
	vm.Interrupt = interrupt
	var halt func()
	halt = func() {
		expired = true
		interrupt <- halt
		panic(scriptTimeoutSignal{})
	}
	timer := time.AfterFunc(timeout, func() {
		interrupt <- halt
	})
	defer timer.Stop()

	if _, err := vm.Run(mockAPIProgram); err != nil {
		return err
	}
	_, err = vm.Run(src)
	return err
}
