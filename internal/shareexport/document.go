package shareexport

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/responseexample"
)

// DocumentFormat selects a standalone, offline documentation format.
type DocumentFormat uint8

const (
	DocumentHTML DocumentFormat = iota
	DocumentMarkdown
	DocumentWord
)

func (format DocumentFormat) Extension() string {
	switch format {
	case DocumentMarkdown:
		return "md"
	case DocumentWord:
		return "docx"
	default:
		return "html"
	}
}

func (format DocumentFormat) Filename() string { return "api-docs." + format.Extension() }

type DocumentOptions struct {
	Format      DocumentFormat
	FolderID    string
	Language    i18n.Lang
	LoadExample func(requestID string) (responseexample.Sample, bool, error)
}

type DocumentPreview struct {
	Data     []byte
	Text     string
	Requests int
	Examples int
}

// ErrDocumentExample deliberately excludes the loader error, which may contain
// credentials or local paths. No partial document is returned on failure.
var ErrDocumentExample = errors.New("could not load document response example")

const (
	documentMaxField  = 16 << 10
	documentMaxBody   = 128 << 10
	documentMaxInput  = 2 << 20
	documentJSONDepth = 32
)

type documentRow struct {
	Key, Value, Description, State string
	Disabled                       bool
}

type documentEntry struct {
	ID, Name, Notes, ItemNotes, RequestID string
	Depth                                 int
	Folder                                bool
	Method, URL, Authentication, Origin   string
	Query, Headers, Form                  []documentRow
	BodyMode, ContentType, Body, Curl     string
	Example                               bool
	Status                                int
	ExampleType, ExampleBody              string
}

type documentView struct {
	L           i18n.DocumentExport
	Name, Notes string
	Date        string
	Variables   []string
	Entries     []documentEntry
	Counts      string
}

type documentScope struct {
	auth    model.Auth
	origin  string
	headers []model.KV
}

func (scope documentScope) folder(item model.Item) documentScope {
	if item.Auth.Type != "" && item.Auth.Type != model.AuthInherit {
		scope.auth, scope.origin = item.Auth, item.Name
	}
	scope.headers = documentMergeHeaders(scope.headers, item.Headers)
	return scope
}

// documentMergeHeaders mirrors execution.ResolveHeaders without importing or
// running the execution pipeline. Disabled rows do not mask an outer scope.
func documentMergeHeaders(inherited, own []model.KV) []model.KV {
	overridden := make(map[string]bool)
	for _, row := range own {
		if !row.Disabled {
			overridden[strings.ToLower(strings.TrimSpace(row.Key))] = true
		}
	}
	merged := make([]model.KV, 0, len(inherited)+len(own))
	for _, row := range inherited {
		if !overridden[strings.ToLower(strings.TrimSpace(row.Key))] {
			merged = append(merged, row)
		}
	}
	return append(merged, own...)
}

// BuildDocument reads saved definitions only. It never resolves variables,
// executes scripts, reads request files, or sends network requests. The optional
// loader is called only for selected requests, after the entire input is checked.
func BuildDocument(col model.Collection, options DocumentOptions) (DocumentPreview, error) {
	if options.Format > DocumentWord {
		return DocumentPreview{}, ErrInvalid
	}
	if len(col.Items) == 0 && options.FolderID == "" {
		return DocumentPreview{}, nil
	}
	if err := checkBounds(col); err != nil {
		return DocumentPreview{}, err
	}
	if err := documentCheckInput(col); err != nil {
		return DocumentPreview{}, err
	}
	scope := documentScope{auth: col.Auth, origin: col.Name, headers: col.Headers}
	if scope.auth.Type == "" || scope.auth.Type == model.AuthInherit {
		scope.auth = model.Auth{Type: model.AuthNone}
	}
	name, notes, items := col.Name, col.Notes, col.Items
	if options.FolderID != "" {
		var found bool
		var find func([]model.Item, documentScope)
		find = func(nodes []model.Item, parent documentScope) {
			for _, item := range nodes {
				if item.Type != model.ItemFolder {
					continue
				}
				next := parent.folder(item)
				if item.ID == options.FolderID {
					found = true
					name, notes, items, scope = item.Name, item.Notes, item.Items, next
					return
				}
				find(item.Items, next)
				if found {
					return
				}
			}
		}
		find(col.Items, scope)
		if !found {
			return DocumentPreview{}, ErrInvalid
		}
	}
	l := i18n.DocumentExportFor(options.Language)
	r := newDocumentRedactor(col, l.FileOmitted)
	view := documentView{L: l, Name: r.text(name), Notes: r.text(notes)}
	for _, row := range col.Variables {
		view.Variables = append(view.Variables, r.text(row.Key))
	}
	preview := DocumentPreview{}
	// Bound accumulated intermediate data as well as the final encoded output.
	budget := documentBudget{}
	if err := budget.strings(documentMaxBody, view.Name, view.Notes); err != nil {
		return DocumentPreview{}, err
	}
	var walk func([]model.Item, documentScope, int) error
	walk = func(nodes []model.Item, parent documentScope, depth int) error {
		for _, item := range nodes {
			entry := documentEntry{ID: fmt.Sprintf("section-%d", len(view.Entries)+1), Name: r.text(item.Name), Notes: r.text(item.Notes), Depth: depth, Folder: item.Type == model.ItemFolder}
			if entry.Folder {
				if err := budget.strings(documentMaxBody, entry.Name, entry.Notes); err != nil {
					return err
				}
				view.Entries = append(view.Entries, entry)
				if err := walk(item.Items, parent.folder(item), depth+1); err != nil {
					return err
				}
				continue
			}
			req := *item.Request
			entry.RequestID = req.ID
			entry.ItemNotes, entry.Notes = entry.Notes, r.text(req.Notes)
			if entry.ItemNotes == entry.Notes {
				entry.ItemNotes = ""
			}
			cfg, origin := req.Auth, ""
			if cfg.Type == model.AuthInherit {
				cfg, origin = parent.auth, parent.origin
			}
			entry.Authentication = r.text(string(cfg.Type))
			if cfg.Type == "" || cfg.Type == model.AuthNone {
				entry.Authentication = l.NoAuth
			}
			if origin != "" {
				entry.Origin = fmt.Sprintf(l.Inherited, r.text(origin))
			}
			if cfg.Type == model.AuthAPIKey {
				entry.Authentication += " (" + r.text(cfg.Key) + ")"
			}
			headers := documentMergeHeaders(parent.headers, req.Headers)
			if err := documentFillRequest(&entry, req, headers, cfg, r, l); err != nil {
				return err
			}
			if err := documentCheckEntry(&budget, entry); err != nil {
				return err
			}
			preview.Requests++
			view.Entries = append(view.Entries, entry)
		}
		return nil
	}
	if err := walk(items, scope, 0); err != nil {
		return DocumentPreview{}, err
	}
	if preview.Requests == 0 {
		return DocumentPreview{}, nil
	}
	// Complete definition validation/redaction before invoking any loader. An
	// invalid later request must not cause earlier callbacks as a side effect.
	if options.LoadExample != nil {
		for index := range view.Entries {
			entry := &view.Entries[index]
			if entry.Folder {
				continue
			}
			sample, ok, err := options.LoadExample(entry.RequestID)
			if err != nil {
				return DocumentPreview{}, ErrDocumentExample
			}
			if !ok {
				continue
			}
			if err := budget.strings(documentMaxBody, sample.Body); err != nil {
				return DocumentPreview{}, err
			}
			if err := budget.strings(documentMaxField, sample.ContentType); err != nil {
				return DocumentPreview{}, err
			}
			entry.Example, entry.Status, entry.ExampleType = true, sample.Status, r.text(sample.ContentType)
			entry.ExampleBody, err = r.body(sample.Body, strings.Contains(strings.ToLower(sample.ContentType), "json"))
			if err != nil {
				return DocumentPreview{}, err
			}
			if err := budget.strings(maxOutput, entry.ExampleBody, entry.ExampleType); err != nil {
				return DocumentPreview{}, err
			}
			preview.Examples++
		}
	}
	view.Counts = fmt.Sprintf(l.Counts, preview.Requests, preview.Examples)
	out := &documentWriter{}
	var err error
	switch options.Format {
	case DocumentHTML:
		err = documentHTML.Execute(out, view)
	case DocumentMarkdown:
		err = documentWriteMarkdown(out, view)
	case DocumentWord:
		view.Date = time.Now().Format("2006-01-02")
		text := &documentWriter{}
		err = documentWriteDOCX(out, text, view)
		preview.Text = text.String()
	}
	if err != nil {
		if errors.Is(err, ErrLimit) {
			return DocumentPreview{}, ErrLimit
		}
		return DocumentPreview{}, ErrInvalid
	}
	preview.Data = out.Bytes()
	return preview, nil
}

// documentWriter never allocates a buffer larger than maxOutput.
type documentWriter struct{ bytes.Buffer }

func (w *documentWriter) Write(p []byte) (int, error) {
	if len(p) > maxOutput-w.Len() {
		return 0, ErrLimit
	}
	return w.Buffer.Write(p)
}

func (w *documentWriter) WriteString(s string) (int, error) {
	if len(s) > maxOutput-w.Len() {
		return 0, ErrLimit
	}
	return w.Buffer.WriteString(s)
}

type documentBudget struct{ total, rows int }

func (b *documentBudget) strings(limit int, values ...string) error {
	for _, value := range values {
		if len(value) > limit || len(value) > documentMaxInput-b.total {
			return ErrLimit
		}
		b.total += len(value)
		if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
			return ErrInvalid
		}
	}
	return nil
}

func (b *documentBudget) kv(rows []model.KV) error {
	b.rows += len(rows)
	if b.rows > maxRows {
		return ErrLimit
	}
	for _, row := range rows {
		if err := b.strings(documentMaxField, row.Key, row.Value, row.Description); err != nil {
			return err
		}
	}
	return nil
}

func (b *documentBudget) auth(a model.Auth) error {
	return b.strings(documentMaxField, string(a.Type), a.Token, a.Username, a.Password, a.Key, a.Value, string(a.In))
}

func documentCheckInput(col model.Collection) error {
	b := documentBudget{}
	if err := b.strings(documentMaxField, col.ID, col.Name, col.Notes); err != nil {
		return err
	}
	if err := b.auth(col.Auth); err != nil {
		return err
	}
	if err := b.kv(col.Headers); err != nil {
		return err
	}
	if err := b.kv(col.Variables); err != nil {
		return err
	}
	if col.EnvironmentScope != nil {
		for _, env := range col.EnvironmentScope.Local {
			if err := b.kv(env.Variables); err != nil {
				return err
			}
		}
	}
	ids := make(map[string]bool)
	var walk func([]model.Item) error
	walk = func(items []model.Item) error {
		for _, item := range items {
			if item.ID != "" && ids[item.ID] {
				return ErrInvalid
			}
			ids[item.ID] = true
			if err := b.strings(documentMaxField, item.ID, item.Name, item.Notes); err != nil {
				return err
			}
			if err := b.auth(item.Auth); err != nil {
				return err
			}
			if err := b.kv(item.Headers); err != nil {
				return err
			}
			if item.Request != nil {
				r := item.Request
				if err := b.strings(documentMaxField, r.ID, r.Name, r.Notes, string(r.Method), r.URL, string(r.Body.Mode), r.Body.ContentType, r.Body.FilePath); err != nil {
					return err
				}
				if err := b.strings(documentMaxBody, r.Body.Text); err != nil {
					return err
				}
				if err := documentCheckJSONDepth(r.Body.Text); err != nil {
					return err
				}
				if err := b.auth(r.Auth); err != nil {
					return err
				}
				for _, rows := range [][]model.KV{r.Params, r.Headers, r.Body.URLEncoded} {
					if err := b.kv(rows); err != nil {
						return err
					}
				}
				b.rows += len(r.Body.Form)
				if b.rows > maxRows {
					return ErrLimit
				}
				for _, field := range r.Body.Form {
					if err := b.strings(documentMaxField, field.Key, field.Value); err != nil {
						return err
					}
				}
			}
			if err := walk(item.Items); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(col.Items)
}

func documentCheckEntry(b *documentBudget, e documentEntry) error {
	if err := b.strings(maxOutput, e.Name, e.Notes, e.ItemNotes, e.Method, e.URL, e.Authentication, e.Origin, e.BodyMode, e.ContentType, e.Body, e.Curl, e.ExampleType, e.ExampleBody); err != nil {
		return err
	}
	for _, rows := range [][]documentRow{e.Query, e.Headers, e.Form} {
		for _, row := range rows {
			if err := b.strings(maxOutput, row.Key, row.Value, row.Description, row.State); err != nil {
				return err
			}
		}
	}
	return nil
}
