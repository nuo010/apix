package gui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/responseexample"
	"github.com/apix/apix/internal/shareexport"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type collectionDocumentExportState struct {
	open, confirmed  bool
	format, selected shareexport.DocumentFormat
	preview          shareexport.DocumentPreview
	fileView         responseCodeView
	problem          string
	job              *collectionDocumentJob
	effect           *ui.EffectState[shareexport.DocumentPreview, *collectionDocumentJob]
}

type collectionDocumentJob struct {
	collection model.Collection
	folderID   string
	format     shareexport.DocumentFormat
	language   i18n.Lang
	path       string
	data       []byte
}

var collectionDocumentFormats = [...]shareexport.DocumentFormat{shareexport.DocumentHTML, shareexport.DocumentMarkdown, shareexport.DocumentWord}

func (a *App) collectionDocumentExportEntry(c ui.C, tab *Tab, exists bool) {
	labels, theme := i18n.DocumentExportFor(a.S.Lang), c.Theme()
	ui.Row(c).FillWidth().PadTop(Space3).Gap(Space3).Items(ui.Center).Children(func() {
		ui.Icon(c, icons.Download).Size(Space6, Space6).Color(theme.MutedForeground)
		ui.Column(c).Grow(1).MinWidth(0).Gap(Space1).Children(func() {
			ui.Text(c, labels.Title)
			ui.Wrap(c, labels.EntryHelp).Muted().FontSize(theme.Metrics.FontSizeS)
		})
		if ui.Button(c, labels.Title).Icon(icons.ChevronRight).IconOnly().Ghost().Disabled(!exists).Clicked() {
			c.After(func() { a.buildCollectionDocumentExport(tab, shareexport.DocumentHTML) })
		}
	})
}

func (a *App) buildCollectionDocumentExport(tab *Tab, format shareexport.DocumentFormat) {
	state := &a.collections.settings[tab.ID].documentExport
	*state = collectionDocumentExportState{open: true, format: format, selected: format}
	col, _, exists := a.collectionSettingsTarget(tab)
	if !exists {
		state.problem = a.S.Collections.SettingsMissing
		return
	}
	col.Items = cloneCollectionItems(col.Items)
	state.job = &collectionDocumentJob{collection: col, folderID: tab.TargetID, format: format, language: a.S.Lang}
	state.effect = ui.NewEffectKeyed(runCollectionDocumentJob)
}

func runCollectionDocumentJob(ctx context.Context, job *collectionDocumentJob) (shareexport.DocumentPreview, error) {
	if err := ctx.Err(); err != nil {
		return shareexport.DocumentPreview{}, err
	}
	if job.path != "" {
		return shareexport.DocumentPreview{}, storage.WriteFileAtomic(job.path, job.data)
	}
	return shareexport.BuildDocument(job.collection, shareexport.DocumentOptions{
		Format: job.format, FolderID: job.folderID, Language: job.language,
		LoadExample: func(requestID string) (responseexample.Sample, bool, error) {
			if err := ctx.Err(); err != nil {
				return responseexample.Sample{}, false, err
			}
			return responseexample.Load(responseexample.Key{CollectionID: job.collection.ID, RequestID: requestID})
		},
	})
}

func (a *App) collectionDocumentExportDialog(c ui.C, tab *Tab, draft *collectionSettingsDraft) {
	state, labels := &draft.documentExport, i18n.DocumentExportFor(a.S.Lang)
	if !state.open {
		return
	}
	if state.job != nil {
		ui.Effect(c, state.effect, state.job)
		if preview, err, done := state.effect.Take(); done {
			saving := state.job.path != ""
			state.job, state.effect = nil, nil
			switch {
			case err != nil && saving:
				state.problem = labels.SaveFailed
			case errors.Is(err, shareexport.ErrLimit):
				state.problem = labels.Limit
			case errors.Is(err, shareexport.ErrDocumentExample):
				state.problem = labels.ExampleFailed
			case err != nil:
				state.problem = labels.Invalid
			case saving:
				*state = collectionDocumentExportState{}
				a.Toast(labels.Saved, "", ui.ToastSuccess)
				return
			case preview.Requests == 0:
				state.problem = labels.Empty
			default:
				state.preview = preview
				text := string(preview.Data)
				if state.format == shareexport.DocumentWord {
					text = preview.Text
				}
				state.fileView.set(text, nil)
			}
		}
	}
	busy := state.job != nil
	spec := ui.ModalSpec{Width: 30 * Space6, Height: 25 * Space6, NoClose: busy}
	dismissed := ui.ModalWith(c, &state.open, labels.Title, spec, func() {
		ui.Column(c).Fill().Gap(Space2).Children(func() {
			ui.Select(c, &state.selected, collectionDocumentFormats[:], func(format shareexport.DocumentFormat) string {
				return documentFormatLabel(labels, format)
			}).Label(labels.Format).FillWidth().Disabled(busy)
			if format := state.selected; format != state.format && !busy {
				c.After(func() { a.buildCollectionDocumentExport(tab, format) })
			}
			ui.Wrap(c, labels.Privacy).Muted().FontSize(c.Theme().Metrics.FontSizeS)
			help := labels.HTMLHelp
			switch state.format {
			case shareexport.DocumentMarkdown:
				help = labels.MarkdownHelp
			case shareexport.DocumentWord:
				help = labels.WordHelp
			}
			ui.Wrap(c, help).Muted().FontSize(c.Theme().Metrics.FontSizeS)
			if state.problem != "" {
				ui.Wrap(c, state.problem).Color(c.Theme().Danger)
			}
			if busy && len(state.preview.Data) == 0 {
				ui.Text(c, labels.Building).Muted()
			}
			if len(state.preview.Data) > 0 {
				ui.Text(c, fmt.Sprintf(labels.Counts, state.preview.Requests, state.preview.Examples)).Bold()
				previewLabel := labels.Preview
				if state.format == shareexport.DocumentWord {
					previewLabel = labels.WordPreview
				}
				ui.Text(c, previewLabel).Bold().FontSize(c.Theme().Metrics.FontSizeS)
				state.fileView.declare(c.Key("document-file"), previewLabel, a.palette, false, nil)
				ui.Checkbox(c, &state.confirmed, labels.Confirm).Disabled(busy)
			}
		})
	}, func() {
		if ui.Button(c, a.S.Collections.Cancel).Outline().Disabled(busy).Clicked() {
			c.After(func() { *state = collectionDocumentExportState{} })
		}
		if ui.Button(c, labels.Save).Icon(icons.Save).Disabled(busy || !state.confirmed || len(state.preview.Data) == 0 || state.selected != state.format).Clicked() {
			c.After(func() { a.saveCollectionDocumentExport(state) })
		}
	})
	if dismissed {
		c.After(func() { *state = collectionDocumentExportState{} })
	}
}

func documentFormatLabel(labels i18n.DocumentExport, format shareexport.DocumentFormat) string {
	switch format {
	case shareexport.DocumentMarkdown:
		return labels.Markdown
	case shareexport.DocumentWord:
		return labels.Word
	default:
		return labels.HTML
	}
}

func (a *App) saveCollectionDocumentExport(state *collectionDocumentExportState) {
	labels := i18n.DocumentExportFor(a.S.Lang)
	extension := state.format.Extension()
	path, err := app.SaveFile(app.SaveFileOptions{
		Title: labels.Save, SuggestedName: state.format.Filename(), DefaultExtension: extension,
		Filters: []app.FileFilter{{Name: strings.ToUpper(extension), Pattern: "*." + extension}},
	})
	if errors.Is(err, app.ErrCanceled) || err == nil && path == "" {
		return
	}
	if err != nil {
		state.problem = labels.SaveFailed
		return
	}
	state.problem = ""
	state.job = &collectionDocumentJob{path: path, data: state.preview.Data}
	state.effect = ui.NewEffectKeyed(runCollectionDocumentJob)
}
