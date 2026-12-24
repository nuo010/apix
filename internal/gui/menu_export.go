package gui

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type menuExportState struct {
	open, environments, picking bool
	job                         *menuExportJob
	effect                      *ui.EffectState[struct{}, *menuExportJob]
}

type menuExportJob struct {
	path         string
	environments bool
	collections  []model.Collection
	shared       []model.Environment
}

func (a *App) openMenuExport(environments bool) {
	if a.menuExport.job != nil || a.menuExport.picking {
		return
	}
	a.menuExport = menuExportState{open: true, environments: environments}
}

func (a *App) menuExportDialog(c ui.C) {
	state := &a.menuExport
	// Keep declaring pending work after the confirmation dialog closes.
	if state.job != nil {
		ui.Effect(c, state.effect, state.job)
		if _, err, done := state.effect.Take(); done {
			*state = menuExportState{}
			if err != nil {
				a.Toast(a.S.Common.Error, "", ui.ToastError)
			} else {
				a.Toast(a.S.Titlebar.ExportFinished, "", ui.ToastSuccess)
			}
		}
	}
	if !state.open {
		return
	}
	title := a.S.Titlebar.ExportAllCollections
	if state.environments {
		title = a.S.Titlebar.ExportAllEnvironments
	}
	dismissed := ui.ModalWith(c, &state.open, title, ui.ModalSpec{Width: 24 * Space6}, func() {
		ui.Wrap(c, a.S.Titlebar.NativeExportWarning)
	}, func() {
		if ui.Button(c, a.S.Common.Cancel).Outline().Disabled(state.picking).Clicked() {
			c.After(func() { state.open = false })
		}
		if ui.Button(c, a.S.Settings.Export).Disabled(state.picking).Clicked() {
			c.After(a.saveMenuExport)
		}
	})
	if dismissed {
		c.After(func() { state.open = false })
	}
}

func (a *App) saveMenuExport() {
	state := &a.menuExport
	if !state.open || state.job != nil || state.picking {
		return
	}
	state.picking = true
	defer func() { state.picking = false }()
	job := &menuExportJob{environments: state.environments, collections: a.Svc.Collections.List()}
	for i, col := range job.collections {
		if job.environments {
			job.collections[i] = model.Collection{ID: col.ID, EnvironmentScope: col.EnvironmentScope.Clone()}
		} else {
			job.collections[i] = menuExportCollectionSnapshot(col)
		}
	}
	title, name := a.S.Titlebar.ExportAllCollections, "apix-collections.zip"
	if job.environments {
		title, name = a.S.Titlebar.ExportAllEnvironments, "apix-environments.zip"
		job.shared = a.Svc.Environments.List()
		for i := range job.shared {
			job.shared[i].Variables = slices.Clone(job.shared[i].Variables)
		}
	}
	path, err := app.SaveFile(app.SaveFileOptions{
		Title: title, SuggestedName: name, DefaultExtension: "zip",
		Filters: []app.FileFilter{{Name: "ZIP", Pattern: "*.zip"}},
	})
	if errors.Is(err, app.ErrCanceled) || err == nil && path == "" {
		return
	}
	if err != nil {
		a.Toast(a.S.Common.Error, "", ui.ToastError)
		return
	}
	job.path = path
	state.open, state.job = false, job
	state.effect = ui.NewEffectKeyed(runMenuExportJob)
}

func runMenuExportJob(ctx context.Context, job *menuExportJob) (struct{}, error) {
	data, err := buildMenuExportZIP(ctx, job)
	if err != nil {
		return struct{}{}, err
	}
	if err := ctx.Err(); err != nil {
		return struct{}{}, err
	}
	return struct{}{}, storage.WriteFileAtomic(job.path, data)
}

func buildMenuExportZIP(ctx context.Context, job *menuExportJob) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	write := func(name string, value any) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry, err := archive.Create(name)
		if err != nil {
			return err
		}
		encoder := json.NewEncoder(entry)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	}
	collectionIDs := make([]string, len(job.collections))
	for i, col := range job.collections {
		collectionIDs[i] = col.ID
	}
	collectionPaths := menuExportSegments(collectionIDs)
	if job.environments {
		sharedIDs := make([]string, len(job.shared))
		for i, env := range job.shared {
			sharedIDs[i] = env.ID
		}
		sharedPaths := menuExportSegments(sharedIDs)
		for i, env := range job.shared {
			if err := write("environments/"+sharedPaths[i]+".json", env); err != nil {
				return nil, err
			}
		}
		for i, col := range job.collections {
			if col.EnvironmentScope == nil {
				continue
			}
			local := col.EnvironmentScope.Local
			localIDs := make([]string, len(local))
			for j, env := range local {
				localIDs[j] = env.ID
			}
			localPaths := menuExportSegments(localIDs)
			for j, env := range local {
				if err := write("collection-environments/"+collectionPaths[i]+"/"+localPaths[j]+".json", env); err != nil {
					return nil, err
				}
			}
		}
	} else {
		for i, col := range job.collections {
			if err := write("collections/"+collectionPaths[i]+".json", col); err != nil {
				return nil, err
			}
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), ctx.Err()
}

func menuExportSegments(ids []string) []string {
	reserved, used := make(map[string]bool), make(map[string]bool)
	for _, id := range ids {
		if menuExportSafeID(id) {
			reserved[id] = true
		}
	}
	paths := make([]string, len(ids))
	for i, id := range ids {
		if menuExportSafeID(id) && !used[id] {
			paths[i], used[id] = id, true
			continue
		}
		for sequence := i + 1; ; sequence++ {
			fallback := fmt.Sprintf("item-%06d", sequence)
			if !reserved[fallback] && !used[fallback] {
				paths[i], used[fallback] = fallback, true
				break
			}
		}
	}
	return paths
}

func menuExportSafeID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, ch := range id {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func menuExportCollectionSnapshot(col model.Collection) model.Collection {
	col.Headers = slices.Clone(col.Headers)
	col.Variables = slices.Clone(col.Variables)
	col.EnvironmentScope = col.EnvironmentScope.Clone()
	col.Items = menuExportItemsSnapshot(col.Items)
	return col
}

// Copy every native slice before the effect; fake services may share backing data.
func menuExportItemsSnapshot(items []model.Item) []model.Item {
	items = slices.Clone(items)
	for i := range items {
		item := &items[i]
		item.Headers = slices.Clone(item.Headers)
		item.Items = menuExportItemsSnapshot(item.Items)
		if item.Request == nil {
			continue
		}
		req := *item.Request
		req.Params = slices.Clone(req.Params)
		req.Headers = slices.Clone(req.Headers)
		req.Body.Form = slices.Clone(req.Body.Form)
		req.Body.URLEncoded = slices.Clone(req.Body.URLEncoded)
		if req.Example != nil {
			example := *req.Example
			example.Headers = slices.Clone(example.Headers)
			example.Body = slices.Clone(example.Body)
			example.Cookies = slices.Clone(example.Cookies)
			example.Timeline = slices.Clone(example.Timeline)
			example.Conn.DNSAddrs = slices.Clone(example.Conn.DNSAddrs)
			req.Example = &example
		}
		item.Request = &req
	}
	return items
}
