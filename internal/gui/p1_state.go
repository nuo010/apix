package gui

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/apix/apix/internal/cookies"
	"github.com/apix/apix/internal/execution"
	"github.com/apix/apix/internal/globals"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/mtls"
	"github.com/apix/apix/internal/netlog"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/ui"
)

type historyViewTab uint8

const (
	historyTabList historyViewTab = iota
	historyTabNetLog
	historyTabStats
)

var historyViewTabs = []historyViewTab{historyTabList, historyTabNetLog, historyTabStats}

// p1State holds all UI state and stores for P1 features so App only needs one field.
type p1State struct {
	initialized bool
	globals     *globals.Store
	certs       *mtls.Store
	cookies     *cookies.Store
	netlog      *netlog.Log

	globalsUI  globalsUIState
	proxyUI    proxySettingsUIState
	mtlsUI     mtlsUIState
	cookiesUI  cookieManagerState
	netlogUI   netlogUIState
	historyTab historyViewTab
}

func (a *App) ensureP1() *p1State {
	p := &a.p1
	if p.initialized {
		return p
	}
	p.initialized = true
	p.netlog = netlog.New(netlog.DefaultCapacity)

	// Prefer explicit APIX_HOME when set; otherwise use storage.Dir() for real runs.
	dir := os.Getenv("APIX_HOME")
	if dir == "" {
		if d, err := storage.Dir(); err == nil {
			dir = d
		}
	}
	if dir != "" {
		if p.globals == nil {
			if st, err := globals.Open(dir); err == nil {
				p.globals = st
			}
		}
		if p.certs == nil {
			if st, err := mtls.Open(dir); err == nil {
				p.certs = st
			}
		}
		if p.cookies == nil {
			if st, err := cookies.Open(dir); err == nil {
				p.cookies = st
			}
		}
	}
	if p.globals == nil {
		p.globals = globals.NewMemory()
	}
	if p.certs == nil {
		p.certs = mtls.NewMemory()
	}
	if p.cookies == nil {
		p.cookies = cookies.NewMemory()
	}
	return p
}

// p1ModuleDir returns the sandboxed scripts directory for local require().
func (a *App) p1ModuleDir() string {
	dir := os.Getenv("APIX_HOME")
	if dir == "" {
		if d, err := storage.Dir(); err == nil {
			dir = d
		}
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "scripts")
}

// applyScriptVarWriteBack persists pm.environment.set/unset and pm.globals.set/unset
// when Settings.PersistScriptVars is enabled.
func (a *App) applyScriptVarWriteBack(job *sendJob, r execution.Result) {
	if !job.writeBack || !a.Svc.Settings.Get().PersistScriptVars || r.Err != nil || r.Pre.Err != nil || r.Tests.Err != nil {
		return
	}
	p := a.ensureP1()
	if len(r.GlobalMutations) > 0 {
		for _, m := range r.GlobalMutations {
			var err error
			if m.Unset {
				err = p.globals.Unset(m.Key)
			} else {
				err = p.globals.Set(m.Key, m.Value)
			}
			if err != nil {
				a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
				break
			}
		}
		p.globalsUI.loaded = false
	}
	if len(r.EnvMutations) > 0 && job.environmentID != "" {
		var env model.Environment
		var col model.Collection
		var ok bool
		if job.localEnvOwner != "" {
			col, _ = a.Svc.Collections.Get(job.localEnvOwner)
			env, ok = col.EnvironmentScope.FindLocal(job.environmentID)
		} else {
			env, ok = a.Svc.Environments.Get(job.environmentID)
		}
		if !ok {
			return
		}
		varsList := slices.Clone(env.Variables)
		for _, m := range r.EnvMutations {
			if m.Unset {
				varsList = slices.DeleteFunc(varsList, func(kv model.KV) bool { return kv.Key == m.Key })
				continue
			}
			updated := false
			for i := len(varsList) - 1; i >= 0; i-- {
				if varsList[i].Key == m.Key {
					varsList[i].Value = m.Value
					varsList[i].Disabled = false
					updated = true
					break
				}
			}
			if !updated {
				varsList = append(varsList, model.KV{Key: m.Key, Value: m.Value})
			}
		}
		env.Variables = varsList
		if job.localEnvOwner != "" {
			col.EnvironmentScope = col.EnvironmentScope.Clone()
			index := slices.IndexFunc(col.EnvironmentScope.Local, func(item model.Environment) bool { return item.ID == env.ID })
			col.EnvironmentScope.Local[index] = env
			if err := a.Svc.Collections.Save(col); err != nil {
				a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
			}
			return
		}
		if err := a.Svc.Environments.Save(env); err != nil {
			a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
			return
		}
		for _, d := range a.env.drafts {
			if d.id == env.ID && !d.dirty() {
				*d = *newEnvDraft(env)
			}
		}
	}
}

func (a *App) p1Dialogs(c ui.C) {
	a.cookieManagerDialog(c)
	a.mtlsAddDialog(c)
}
