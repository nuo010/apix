// Package syncing stores an encrypted snapshot of apix data in one remote file.
package syncing

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"slices"

	"github.com/apix/apix/internal/cloudsync"
	"github.com/apix/apix/internal/globals"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
)

const MaxBytes = 32 << 20
const iterations = 600000

var ErrPassword = errors.New("incorrect password or damaged backup")

// Snapshot contains data that is portable across computers. Cookie jars, client
// private keys, edits to saved requests and sync credentials are excluded.
type Snapshot struct {
	Version      int                  `json:"version"`
	Collections  []model.Collection   `json:"collections"`
	Environments []model.Environment  `json:"environments"`
	Settings     model.Settings       `json:"settings"`
	History      []model.HistoryEntry `json:"history"`
	Drafts       []model.Request      `json:"drafts,omitzero"`
	// nil means a legacy snapshot did not capture globals; [] explicitly clears them.
	Globals []model.KV `json:"globals,omitzero"`
}

type envelope struct {
	Format string `json:"format"`
	Salt   []byte `json:"salt"`
	Nonce  []byte `json:"nonce"`
	Data   []byte `json:"data"`
}

func Seal(snapshot Snapshot, password string) ([]byte, error) {
	if len(password) < 8 {
		return nil, errors.New("backup password must contain at least 8 characters")
	}
	plain, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	if len(plain) > MaxBytes/2 {
		return nil, errors.New("backup exceeds size limit")
	}
	file := envelope{Format: "apix-backup-v1", Salt: make([]byte, 16), Nonce: make([]byte, 12)}
	if _, err = rand.Read(file.Salt); err != nil {
		return nil, err
	}
	if _, err = rand.Read(file.Nonce); err != nil {
		return nil, err
	}
	key, err := pbkdf2.Key(sha256.New, password, file.Salt, iterations, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	file.Data = gcm.Seal(nil, file.Nonce, plain, []byte(file.Format))
	return json.Marshal(file)
}

func Open(data []byte, password string) (Snapshot, error) {
	if len(data) > MaxBytes+1<<16 {
		return Snapshot{}, errors.New("backup exceeds size limit")
	}
	var file envelope
	if json.Unmarshal(data, &file) != nil || file.Format != "apix-backup-v1" || len(file.Salt) != 16 || len(file.Nonce) != 12 || len(file.Data) > MaxBytes {
		return Snapshot{}, errors.New("invalid or unsupported apix backup")
	}
	key, err := pbkdf2.Key(sha256.New, password, file.Salt, iterations, 32)
	if err != nil {
		return Snapshot{}, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return Snapshot{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return Snapshot{}, err
	}
	plain, err := gcm.Open(nil, file.Nonce, file.Data, []byte(file.Format))
	if err != nil {
		return Snapshot{}, ErrPassword
	}
	var snapshot Snapshot
	if err := json.Unmarshal(plain, &snapshot); err != nil || snapshot.Version != 1 {
		return Snapshot{}, errors.New("invalid or unsupported apix backup")
	}
	return snapshot, nil
}

// Capture records saved data. Pass the live globals store to include that scope;
// it is kept outside service.Services.
func Capture(svc service.Services, stores ...*globals.Store) Snapshot {
	s := Snapshot{Version: 1, Collections: svc.Collections.List(), Environments: svc.Environments.List(),
		Settings: svc.Settings.Get(), History: svc.History.List()}
	if len(stores) > 0 && stores[0] != nil {
		s.Globals = append([]model.KV{}, stores[0].List()...)
	}
	order(&s)
	return s
}

// Shared omits preferences tied to one computer from cloud synchronization.
// A manually exported file still uses Capture and retains them.
func Shared(svc service.Services, stores ...*globals.Store) Snapshot {
	s := Capture(svc, stores...)
	s.Settings.Theme, s.Settings.FontSize, s.Settings.Language, s.Settings.ActiveEnvID = "", "", "", ""
	return s
}

// Apply replaces the portable data through the live services, so their caches
// and the disk remain consistent. Existing entities are never removed until
// all incoming entities have been saved successfully. Globals are written last
// so an earlier service failure cannot change them.
func Apply(svc service.Services, next Snapshot, stores ...*globals.Store) error {
	if next.Version != 1 {
		return errors.New("unsupported backup version")
	}
	if next.Globals != nil && (len(stores) == 0 || stores[0] == nil) {
		return errors.New("global variable store is unavailable")
	}
	for _, col := range next.Collections {
		if err := svc.Collections.Save(col); err != nil {
			return err
		}
	}
	for _, env := range next.Environments {
		if err := svc.Environments.Save(env); err != nil {
			return err
		}
	}
	cols := map[string]bool{}
	for _, col := range next.Collections {
		cols[col.ID] = true
	}
	for _, col := range svc.Collections.List() {
		if !cols[col.ID] {
			if err := svc.Collections.Delete(col.ID); err != nil {
				return err
			}
		}
	}
	envs := map[string]bool{}
	for _, env := range next.Environments {
		envs[env.ID] = true
	}
	for _, env := range svc.Environments.List() {
		if !envs[env.ID] {
			if err := svc.Environments.Delete(env.ID); err != nil {
				return err
			}
		}
	}
	if err := svc.Settings.Save(next.Settings); err != nil {
		return err
	}
	if err := svc.History.Clear(); err != nil {
		return err
	}
	for i := len(next.History) - 1; i >= 0; i-- {
		if err := svc.History.Add(next.History[i]); err != nil {
			return err
		}
	}
	if next.Globals != nil && !slices.Equal(next.Globals, stores[0].List()) {
		return stores[0].Save(next.Globals)
	}
	return nil
}

func order(s *Snapshot) {
	slices.SortFunc(s.Collections, func(a, b model.Collection) int { return cmpString(a.ID, b.ID) })
	slices.SortFunc(s.Environments, func(a, b model.Environment) int { return cmpString(a.ID, b.ID) })
	slices.SortFunc(s.History, func(a, b model.HistoryEntry) int {
		if n := b.At.Compare(a.At); n != 0 {
			return n
		}
		return cmpString(a.ID, b.ID)
	})
}

func cmpString(a, b string) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// Remote is one backup file on a server. Overwrite replaces whatever it holds.
type Remote interface {
	Get(context.Context) ([]byte, string, error)
	Overwrite(context.Context, []byte) (string, error)
}

// Download reads the remote backup. A server that has no backup yet is
// ErrNotExist, which the caller reports as a failed restore.
func Download(ctx context.Context, remote Remote, password string) (Snapshot, error) {
	data, _, err := remote.Get(ctx)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, cloudsync.ErrNotFound) {
		return Snapshot{}, os.ErrNotExist
	}
	if err != nil {
		return Snapshot{}, err
	}
	return Open(data, password)
}

// Replace uploads snapshot over whatever the remote holds, without reading it
// first. The caller chose to overwrite, so no conditional guard applies.
func Replace(ctx context.Context, remote Remote, snapshot Snapshot, password string) error {
	data, err := Seal(snapshot, password)
	if err != nil {
		return err
	}
	_, err = remote.Overwrite(ctx, data)
	return err
}
