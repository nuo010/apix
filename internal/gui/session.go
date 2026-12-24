package gui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const sessionVersion = 1

// sessionTab records one open request tab. Saved tabs are stored as references
// so a relaunch shows the current saved request; unsaved drafts are stored in
// full, credentials included, so a relaunch never loses authored authentication.
type sessionTab struct {
	CollectionID string         `json:"collection,omitempty"`
	RequestID    string         `json:"request,omitempty"`
	Dirty        bool           `json:"dirty,omitempty"`
	Request      *model.Request `json:"draft,omitempty"`
	ResponseID   string         `json:"responseId,omitempty"`
}

type sessionResponse struct {
	model.Response
	Redirects []model.RedirectHop `json:"redirects,omitempty"`
}

type sessionResponseRef struct {
	fileID, requestID string
	response          *model.Response
}

type sessionFile struct {
	SplitRatio float32      `json:"splitRatio,omitempty"`
	WindowSize gfx.Size     `json:"windowSize,omitempty"`
	Sidebar    float32      `json:"sidebar,omitempty"`
	ClosedTree []string     `json:"closedTree,omitempty"`
	Version    int          `json:"version"`
	Active     int          `json:"active"`
	Tabs       []sessionTab `json:"tabs"`
}

type sessionState struct {
	enabled     bool
	saved       [32]byte
	lastWritten bool
	responses   map[int]sessionResponseRef
	obsolete    []string
}

// EnableSessionRestore makes the desktop app remember open request tabs across
// launches. Tests do not enable it, so unit runs never touch the user profile.
func (a *App) EnableSessionRestore() {
	a.session.enabled = true
	a.restoreSession()
}

func sessionFilePath() (string, error) {
	dir, err := storage.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "session.json"), nil
}

// restoreSession replaces the blank startup tab with the previous session.
// Tabs whose saved request was deleted are skipped.
func (a *App) restoreSession() {
	path, err := sessionFilePath()
	if err != nil {
		return
	}
	var f sessionFile
	if err := storage.ReadJSON(path, &f); err != nil || f.Version != sessionVersion {
		return
	}
	a.collections.closed = make(map[string]bool, len(f.ClosedTree))
	for _, key := range f.ClosedTree {
		a.collections.closed[key] = true
	}
	a.collections.flattenVisible()
	if f.SplitRatio > 0 && f.SplitRatio < 1 {
		a.mainSplit.Ratio = f.SplitRatio
	}
	if f.WindowSize.Width > 0 && f.WindowSize.Height > 0 {
		a.windowSize = f.WindowSize
	}
	if f.Sidebar >= sidebarMinWidth && f.Sidebar <= sidebarMaxWidth {
		a.sideSplit.Pos = f.Sidebar
	}
	restored := make([]*Tab, 0, len(f.Tabs))
	a.session.responses = make(map[int]sessionResponseRef)
	for _, st := range f.Tabs {
		req, dirty, ok := a.restoreSessionTab(st)
		if !ok {
			if st.ResponseID != "" {
				a.session.obsolete = append(a.session.obsolete, st.ResponseID)
			}
			continue
		}
		if req.ID == "" {
			req.ID = storage.NewID()
		}
		a.nextID++
		tab := &Tab{ID: a.nextID, Request: req, CollectionID: st.CollectionID, Dirty: dirty}
		if st.ResponseID != "" {
			var saved sessionResponse
			if responsePath := sessionResponsePath(path, st.ResponseID); responsePath != "" && storage.ReadJSON(responsePath, &saved) == nil {
				saved.Response.Redirects = saved.Redirects
				tab.Response = &saved.Response
				a.session.responses[tab.ID] = sessionResponseRef{st.ResponseID, req.ID, tab.Response}
			}
		}
		tab.send = ui.NewEffectKeyed(a.run)
		restored = append(restored, tab)
	}
	if len(restored) == 0 {
		return
	}
	a.tabs = restored
	a.active = min(max(f.Active, 0), len(restored)-1)
}

func (a *App) restoreSessionTab(st sessionTab) (model.Request, bool, bool) {
	if !st.Dirty && st.CollectionID != "" && st.RequestID != "" {
		if col, found := a.Svc.Collections.Get(st.CollectionID); found {
			if item := model.FindItem(col.Items, st.RequestID); item != nil && item.Type == model.ItemRequest && item.Request != nil {
				return item.Request.Clone(), false, true
			}
		}
	}
	if st.Request != nil {
		return st.Request.Clone(), true, true
	}
	return model.Request{}, false, false
}

// persistSession saves the open tabs after they change. Cheap clean tabs are
// stored as references; only drafts carry request content.
func (a *App) persistSession() {
	if !a.session.enabled || a.mainSplit.Dragging() || a.sideSplit.Dragging() {
		return
	}
	path, err := sessionFilePath()
	if err != nil {
		return
	}
	a.saveSessionResponses(path)
	f := a.sessionSnapshot()
	sum := sha256.Sum256(mustJSON(f))
	if !a.session.lastWritten || sum != a.session.saved {
		if err := writeSession(path, f); err != nil {
			return
		}
		a.session.saved, a.session.lastWritten = sum, true
	}
	for _, id := range a.session.obsolete {
		if obsolete := sessionResponsePath(path, id); obsolete != "" {
			_ = os.Remove(obsolete)
		}
	}
	a.session.obsolete = nil
}

func sessionResponsePath(sessionPath, id string) string {
	if len(id) != 16 {
		return ""
	}
	if _, err := hex.DecodeString(id); err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(sessionPath), "session-responses", id+".json")
}

func (a *App) saveSessionResponses(path string) {
	s := &a.session
	if s.responses == nil {
		s.responses = make(map[int]sessionResponseRef)
	}
	open := make(map[int]bool, len(a.tabs))
	for _, tab := range a.tabs {
		if tab.Kind != requestTabKind {
			continue
		}
		open[tab.ID] = true
		ref := s.responses[tab.ID]
		if ref.fileID != "" && ref.requestID != tab.Request.ID {
			s.obsolete = append(s.obsolete, ref.fileID)
			delete(s.responses, tab.ID)
			ref = sessionResponseRef{}
		}
		if tab.Response == nil || tab.Response == ref.response {
			continue
		}
		fileID := storage.NewID()
		saved := sessionResponse{Response: *tab.Response, Redirects: tab.Response.Redirects}
		if err := storage.WriteFileAtomic(sessionResponsePath(path, fileID), mustJSON(saved)); err != nil {
			continue
		}
		if ref.fileID != "" {
			s.obsolete = append(s.obsolete, ref.fileID)
		}
		s.responses[tab.ID] = sessionResponseRef{fileID, tab.Request.ID, tab.Response}
	}
	for id, ref := range s.responses {
		if !open[id] {
			s.obsolete = append(s.obsolete, ref.fileID)
			delete(s.responses, id)
		}
	}
}

func (a *App) sessionSnapshot() sessionFile {
	f := sessionFile{Version: sessionVersion, Active: -1, SplitRatio: a.mainSplit.Ratio, WindowSize: a.windowSize, Sidebar: a.sideSplit.Pos}
	for key, closed := range a.collections.closed {
		if closed {
			f.ClosedTree = append(f.ClosedTree, key)
		}
	}
	slices.Sort(f.ClosedTree)
	activeID := a.Active().ID
	for _, t := range a.Tabs() {
		if t.Kind != requestTabKind {
			continue
		}
		responseID := a.session.responses[t.ID].fileID
		pristine := t.CollectionID == "" && !t.Dirty && t.Request.URL == "" && t.Request.Name == "" && responseID == ""
		if pristine {
			continue
		}
		entry := sessionTab{CollectionID: t.CollectionID, ResponseID: responseID}
		if t.Dirty || t.CollectionID == "" {
			draft := t.Request.Clone()
			if state := a.websocket.tabs[t.ID]; isWebSocket(draft) && state != nil && state.requestID == t.Request.ID {
				draft.Body.Text = state.message
			}
			entry.Request, entry.Dirty = &draft, true
		} else {
			entry.RequestID = t.Request.ID
		}
		if t.ID == activeID {
			f.Active = len(f.Tabs)
		}
		f.Tabs = append(f.Tabs, entry)
	}
	if len(f.Tabs) == 0 {
		f.Active = -1
	}
	return f
}

// empty reports a session that holds nothing a user would miss, so a pristine
// launch leaves no file behind. Defaults count as unset.
func (f sessionFile) empty() bool {
	return len(f.Tabs) == 0 && len(f.ClosedTree) == 0 &&
		(f.SplitRatio == 0 || f.SplitRatio == 0.5) &&
		f.WindowSize.Width == 0 && (f.Sidebar == 0 || f.Sidebar == SidebarWidth)
}

func writeSession(path string, f sessionFile) error {
	if f.empty() {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return storage.WriteJSON(path, f)
}

func mustJSON(v any) []byte {
	data, _ := json.Marshal(v)
	return data
}
