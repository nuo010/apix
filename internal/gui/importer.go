package gui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/apix/apix/internal/format"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/importer"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Jobs are immutable snapshots. A new pointer identifies every attempt, including
// loading the same file again; effects never read or mutate the App off-thread.
type importFile struct{ path string }
type importParseJob struct {
	input   string
	url     bool
	options importer.Options
}

type importerState struct {
	source                             importSource
	paste, appendToCollection          bool
	fileName, collectionID, folderID   string
	destinations                       []importDestination
	destLabel                          string
	destTree                           ui.TreeState
	destClosed                         map[string]bool
	open, loading, parsing, committing bool
	input, err                         string
	url                                string
	file                               *importFile
	read                               *ui.EffectState[string, *importFile]
	fileDropTarget                     gfx.ID
	fileDropOver                       bool
	job                                *importParseJob
	parse                              *ui.EffectState[importer.Result, *importParseJob]
	preview                            *importer.Result
	reviewedInput                      string
	acknowledged                       bool
	continueWithEnvironment            bool
	environmentHandoff                 *importEnvironmentHandoff
	warnings                           *ui.ListState
	filters                            [3]app.FileFilter
	clipLastSeen                       string
}

type importSource uint8

const (
	importAuto importSource = iota
	importNative
	importPostman
	importApifox
	importApiPost
	importCurl
	importHAR
	importSwagger
	importSwaggerURL
	importUnsupported
)

const maxImportFileSize = importer.MaxInputBytes

var readClipboardText = app.ClipboardText

func readImportFile(ctx context.Context, file *importFile) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f, err := os.Open(file.path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, importer.MaxInputBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > importer.MaxInputBytes {
		return "", &importer.ParseError{Code: "input_too_large", Path: "$"}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return string(data), nil
}

func parseImport(ctx context.Context, job *importParseJob) (importer.Result, error) {
	if err := ctx.Err(); err != nil {
		return importer.Result{}, err
	}
	input, options := job.input, job.options
	if job.url {
		var err error
		input, options.DocumentURL, err = importer.FetchDocument(ctx, job.input)
		if err != nil {
			return importer.Result{}, err
		}
	}
	result, err := importer.ParseWithOptions(input, options)
	if cancel := ctx.Err(); cancel != nil {
		return importer.Result{}, cancel
	}
	return result, err
}

func (s *importerState) content() string {
	if s.usesImportURL() {
		return s.url
	}
	return s.input
}

func (s *importerState) pathOptions() importer.Options { return importer.Options{} }

func (s *importerState) invalidateReview() {
	s.preview, s.reviewedInput, s.acknowledged, s.err = nil, "", false, ""
	s.continueWithEnvironment = false
	s.warnings = nil
}

func (s *importerState) dismiss() {
	if s.environmentHandoff != nil {
		s.environmentHandoff = nil
		s.input, s.fileName = "", ""
	}
	s.open, s.loading, s.parsing, s.committing = false, false, false, false
	s.file, s.job = nil, nil
	s.fileDropTarget, s.fileDropOver = gfx.ID{}, false
	s.invalidateReview()
}

// importDestination is one selectable existing folder in the destination tree. A
// top-level folder (a collection) carries id == "" so an import appends at its
// root; a nested folder carries its item id so the import lands inside it. The
// ownerID is always the top-level collection that must be saved.
type importDestination struct {
	ownerID, id, name, path string
	depth, key              int
	branch                  bool
}

func importDestinationKey(d importDestination) string { return d.ownerID + "/" + d.id }

// chooseDestination records the folder the import will target and drops any review
// that was made against a different destination.
func (a *App) chooseDestination(d importDestination) {
	s := &a.importer
	s.collectionID, s.folderID, s.destLabel = d.ownerID, d.id, d.path
	s.appendToCollection = d.ownerID != ""
	s.invalidateReview()
}

// importDestinationPath labels the chosen folder for the busy state and the review
// line, rebuilt from storage so a collapsed row in the tree still shows its path.
func (a *App) importDestinationPath(collectionID, folderID string) string {
	if collectionID == "" {
		return a.S.Import.NoCollection
	}
	col, ok := a.Svc.Collections.Get(collectionID)
	if !ok {
		return ""
	}
	if folderID == "" {
		return col.Name
	}
	var names []string
	var walk func([]model.Item) bool
	walk = func(items []model.Item) bool {
		for _, item := range items {
			if item.Type != model.ItemFolder {
				continue
			}
			names = append(names, item.Name)
			if item.ID == folderID || walk(item.Items) {
				return true
			}
			names = names[:len(names)-1]
		}
		return false
	}
	if walk(col.Items) {
		return col.Name + " / " + strings.Join(names, " / ")
	}
	return col.Name
}

func (a *App) openImportDialog() {
	s := &a.importer
	s.dismiss()
	s.source = importAuto
	s.paste = false
	a.refreshCollections()
	if s.destClosed == nil {
		s.destClosed = make(map[string]bool)
	}
	// A folder is expandable when the sidebar tree has a folder beneath it, which
	// the collapse that hides rows from this paint must not erase.
	branch := make(map[string]bool)
	for _, n := range a.collections.all {
		if n.branch && n.id != "" {
			branch[n.collectionID+"/"+n.parentID] = true
		}
	}
	s.destinations = s.destinations[:0]
	var stack []string
	hiddenBelow := -1
	for _, n := range a.collections.all {
		if !n.branch {
			continue
		}
		if hiddenBelow >= 0 {
			if n.depth > hiddenBelow {
				continue
			}
			hiddenBelow = -1
		}
		stack = append(stack[:min(n.depth, len(stack))], n.name)
		key := n.collectionID + "/" + n.id
		s.destinations = append(s.destinations, importDestination{ownerID: n.collectionID, id: n.id, name: n.name, path: strings.Join(stack, " / "), depth: n.depth, key: n.key, branch: branch[key]})
		if s.destClosed[key] {
			hiddenBelow = n.depth
		}
	}
	// Keep the destination only while its folder still exists; otherwise clear it so
	// the default logic below can run.
	if s.collectionID != "" {
		if _, ok := a.Svc.Collections.Get(s.collectionID); !ok || (s.folderID != "" && model.FindItem(a.folderItems(s.collectionID), s.folderID) == nil) {
			s.collectionID, s.folderID = "", ""
		}
	}
	// The picker offers existing folders only. Default to the folder bound to the
	// active tab, then the first existing folder, so a real destination is always
	// preselected; an empty workspace leaves none and import falls back to creating
	// a standalone folder.
	if s.collectionID == "" {
		if tab := a.Active(); tab != nil {
			if _, ok := a.Svc.Collections.Get(tab.CollectionID); ok {
				s.collectionID = tab.CollectionID
			}
		}
		if s.collectionID == "" && len(s.destinations) > 0 {
			s.collectionID, s.folderID = s.destinations[0].ownerID, s.destinations[0].id
		}
	}
	s.appendToCollection = s.collectionID != ""
	s.destLabel = a.importDestinationPath(s.collectionID, s.folderID)
	s.destTree = ui.TreeState{}
	s.open = true
}

// folderItems returns a collection's item tree so destination validation can look
// for a nested folder by id.
func (a *App) folderItems(collectionID string) []model.Item {
	if col, ok := a.Svc.Collections.Get(collectionID); ok {
		return col.Items
	}
	return nil
}

func (a *App) openImportCurl(text string) {
	a.openImportDialog()
	s := &a.importer
	s.clipLastSeen = normalizeClipboardCurl(text)
	s.source = importCurl
	s.paste = true
	s.input = text
	s.fileName = ""
	a.reviewImport()
}

func normalizeClipboardCurl(text string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "\ufeff"))
}

func (a *App) ignoreClipboardCurl(text string) {
	a.importer.clipLastSeen = normalizeClipboardCurl(text)
}

// importClipboardCurlIntoNewTab imports the clipboard's cURL command into the
// new empty tab without asking for confirmation. Commands with parse warnings
// open the import review so ignored transport options are seen before sending.
func (a *App) importClipboardCurlIntoNewTab() {
	s := &a.importer
	text, err := readClipboardText()
	if err != nil {
		return
	}
	if len(text) > importer.MaxInputBytes {
		s.clipLastSeen = ""
		return
	}
	normalized := normalizeClipboardCurl(text)
	if normalized == "" || importer.Detect(normalized) != importer.KindCurl {
		s.clipLastSeen = ""
		return
	}
	if normalized == s.clipLastSeen {
		return
	}
	if s.open {
		return
	}
	command := normalized
	if cleaned, ok := importer.ExtractCurl(normalized); ok {
		command = cleaned
	}
	result, err := importer.ParseWithOptions(command, importer.Options{})
	if err != nil || result.Request == nil {
		detail := a.S.Import.InvalidCurl
		if err != nil {
			detail = detail + " " + err.Error()
		}
		s.clipLastSeen = normalized
		a.Toast(a.S.Import.ClipboardCurl, detail, ui.ToastError)
		return
	}
	s.clipLastSeen = normalized
	if len(result.Warnings) > 0 {
		a.openImportCurl(command)
		s.clipLastSeen = normalized
		return
	}
	request := result.Request.Clone()
	formatImportedCurlJSON(&request)
	a.SelectSection(SectionAPIs)
	a.openImportedCurlRequest(request, "")
	a.Toast(a.S.Import.RequestSuccess, "", ui.ToastSuccess)
}

func (a *App) openImportedCurlRequest(req model.Request, collectionID string) {
	a.OpenRequest(req, collectionID)
	if len(req.Params) != 0 {
		return
	}
	body := req.Body
	hasBody := false
	switch body.Mode {
	case model.BodyJSON, model.BodyRaw:
		hasBody = body.Text != ""
	case model.BodyFormData:
		hasBody = len(body.Form) > 0
	case model.BodyURLEncoded:
		hasBody = len(body.URLEncoded) > 0
	case model.BodyBinary:
		hasBody = body.FilePath != ""
	}
	if hasBody {
		a.requestTab(a.Active()).section = requestBody
	}
}

func formatImportedCurlJSON(req *model.Request) {
	if req == nil || req.Body.Mode != model.BodyJSON || req.Body.ContentType == graphQLBodyTag {
		return
	}
	if pretty, err := format.PrettyJSON([]byte(req.Body.Text), "  "); err == nil {
		req.Body.Text = pretty
	}
}

func (a *App) importCurlFromClipboard() {
	text, err := readClipboardText()
	if err != nil {
		a.Toast(a.S.Import.ClipboardCurl, a.S.Import.ClipboardError, ui.ToastError)
		return
	}
	if strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "\ufeff")) == "" {
		a.Toast(a.S.Import.ClipboardCurl, a.S.Import.ClipboardEmpty, ui.ToastError)
		return
	}
	if len(text) > importer.MaxInputBytes {
		a.Toast(a.S.Import.ClipboardCurl, a.S.Import.InputTooLarge, ui.ToastError)
		return
	}
	if importer.Detect(text) != importer.KindCurl {
		a.Toast(a.S.Import.ClipboardCurl, a.S.Import.ClipboardNotCurl, ui.ToastError)
		return
	}
	if cleaned, ok := importer.ExtractCurl(text); ok {
		text = cleaned
	}
	a.openImportCurl(text)
}

func (a *App) importDialog(c ui.C) {
	s := &a.importer
	s.fileDropTarget = gfx.ID{}
	if !s.open {
		s.dismiss()
		return
	}
	if s.preview != nil && s.reviewedInput != s.content() {
		s.invalidateReview()
	}
	if s.loading {
		ui.Effect(c, s.read, s.file)
		if text, err, ok := s.read.Take(); ok {
			s.loading = false
			if err != nil {
				s.err = a.importError(err, a.S.Import.FileError)
			} else {
				s.invalidateReview()
				s.input = text
				s.fileName = filepath.Base(s.file.path)
			}
		}
	}
	if s.parsing {
		ui.Effect(c, s.parse, s.job)
		if result, err, ok := s.parse.Take(); ok {
			s.parsing = false
			// Even a programmatic edit cannot apply a result for older input.
			if s.job.input == s.content() && s.job.url == s.usesImportURL() && s.job.options == s.pathOptions() {
				if err != nil {
					s.err = a.importError(err, a.S.Import.Unknown)
				} else if !s.accepts(result.Kind) {
					s.err = a.S.Import.SourceMismatch
					if s.environmentHandoff != nil {
						s.err = a.S.Import.HandoffEnvironmentOnly
					}
				} else if destinationError := a.importDestinationError(result); destinationError != "" {
					s.err = destinationError
				} else {
					s.preview, s.reviewedInput, s.acknowledged = &result, s.job.input, false
					if handoff := s.environmentHandoff; handoff != nil {
						handoff.candidateURLs = importMissingURLNames(handoff.collection, *result.Environment)
					}
				}
			}
		}
	}
	busy := s.loading || s.parsing || s.committing
	title, description := a.S.Import.ManualTitle, a.S.Import.Description
	if s.environmentHandoff != nil {
		title, description = a.S.Import.HandoffTitle, a.S.Import.HandoffDescription
	}
	ui.ModalWith(c, &s.open, title, ui.ModalSpec{
		Description: description, Width: Space6 * 44, Height: min(Space6*31, c.Bounds().Height-Space4*2),
	}, func() {
		gap := Space2
		if c.Bounds().Height < Space6*30 {
			gap = Space1
		}
		ui.Column(c).Fill().Gap(gap).Children(func() {
			if s.preview != nil {
				a.importReview(c)
			} else if s.environmentHandoff != nil {
				a.importEnvironmentSetup(c.Key("environment-handoff"), busy)
			} else {
				a.importSetup(c, busy)
			}
			if s.loading {
				ui.Text(c, a.S.Import.Loading).Muted()
			}
			if s.parsing {
				ui.Text(c, a.S.Import.Parsing).Muted()
			}
			if s.err != "" {
				ui.Scroll(c).FillWidth().Height(Space6 * 3).Shrink(0).Scrollbars().Children(func() {
					ui.Wrap(c, s.err).Color(c.Theme().Danger).FillWidth()
				})
			}
		})
	}, func() {
		if ui.Button(c, a.S.Import.Cancel).Outline().Clicked() {
			s.dismiss()
		}
		if s.preview == nil {
			if ui.Button(c, a.S.Import.Review).Disabled(busy || strings.TrimSpace(s.content()) == "").Clicked() {
				a.reviewImport()
			}
		} else {
			if ui.Button(c, a.S.Import.Back).Outline().Disabled(busy).Clicked() {
				s.invalidateReview()
				if s.environmentHandoff == nil {
					s.paste = true
				}
			}
			allowed := s.preview != nil && (len(s.preview.Warnings) == 0 || s.acknowledged)
			if ui.Button(c, a.S.Import.Submit).Disabled(busy || !allowed).Clicked() {
				s.committing = true
				c.After(func() { a.performImport() })
			}
		}
	})
	if s.fileDropTarget.IsZero() {
		s.fileDropOver = false
	}
	// Modal dismissal (Escape, outside click, close) also invalidates late work
	// and a queued commit. The next paint stops declaring its effects.
	if !s.open {
		s.dismiss()
	}
}

func (s *importerState) accepts(kind importer.Kind) bool {
	if s.environmentHandoff != nil {
		return kind == importer.KindPostmanEnvironment || kind == importer.KindNativeEnvironment
	}
	switch s.source {
	case importNative:
		return kind == importer.KindNativeCollection || kind == importer.KindNativeEnvironment
	case importPostman, importApifox, importApiPost:
		return kind == importer.KindPostman || kind == importer.KindPostmanEnvironment
	case importCurl:
		return kind == importer.KindCurl
	case importHAR:
		return kind == importer.KindHAR
	case importSwagger, importSwaggerURL:
		return kind == importer.KindSwagger || kind == importer.KindOpenAPI
	default:
		return s.source == importAuto
	}
}

func (a *App) importSourceHelp() string {
	s, text := &a.importer, a.S.Import
	switch s.source {
	case importNative:
		return text.NativeHelp
	case importPostman:
		return text.PostmanHelp
	case importApifox:
		return text.ApifoxHelp
	case importApiPost:
		return text.ApiPostHelp
	case importCurl:
		return text.CurlHelp
	case importHAR:
		return text.HARHelp
	case importSwagger:
		return text.SwaggerHelp
	case importSwaggerURL:
		return text.SwaggerURLHelp
	default:
		return text.AutoHelp
	}
}

func (a *App) importSetup(c ui.C, busy bool) {
	s, text, theme := &a.importer, a.S.Import, c.Theme()
	compact := c.Bounds().Height < Space6*30
	ui.Text(c, text.Location)
	if busy {
		ui.Text(c, s.destLabel).Ellipsis().MaxWidth(Space6 * 20)
	} else {
		a.importLocationTree(c)
	}
	ui.Divider(c)
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		if ui.Button(c, text.SelectFile).Small().Outline().Icon(icons.Upload).Disabled(busy).Clicked() {
			c.After(a.chooseImportFile)
		}
		if s.fileName != "" {
			ui.Text(c, s.fileName).Grow(1).MinWidth(0).Ellipsis().Color(theme.Primary)
		}
		ui.Spacer(c).Grow(1)
	})
	panel := ui.ButtonBase(c, text.LoadFile).FillWidth().Grow(1).MinHeight(theme.Metrics.ControlHeight*2).
		Background(a.palette.TableHeader).Border(Space1/4, theme.Border).Radius(theme.Metrics.RadiusControl).
		Hover(ui.Look{}.Border(theme.Primary).Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).Focus(ui.Look{}.Ring(Space1/2, theme.Ring)).Transition().Disabled(busy)
	panelID := ui.ID(c)
	panel.HitWith(panelID, text.LoadFile, gfx.HitOptions{Role: gfx.RoleButton, Disabled: busy})
	if !busy {
		s.fileDropTarget = panelID
		if s.fileDropOver {
			panel.Background(theme.Hover).Border(Space1/4, theme.Primary)
		}
	}
	panel.Children(func() {
		ui.Column(c).FillWidth().Center().Pad(Space3).Gap(Space2).Children(func() {
			large := !compact && s.err == "" && !busy
			if large {
				ui.Row(c).Size(Space6*2, Space6*2).Center().Radius(theme.Metrics.RadiusSurface).Background(theme.Secondary).Children(func() {
					ui.Icon(c, icons.Upload).Size(Space6, Space6).Color(theme.MutedForeground)
				})
			}
			if s.fileName != "" {
				ui.Text(c, fmt.Sprintf(text.FileLoaded, s.fileName, float64(len(s.input))/1024)).Ellipsis().FillWidth().TextCenter().Color(theme.Primary)
			} else {
				ui.Text(c, text.LoadFile).Color(theme.Primary)
			}
			ui.Wrap(c, a.importSourceHelp()).FillWidth().TextCenter().FontSize(theme.Metrics.FontSizeS).Muted()
			if large {
				ui.Wrap(c, text.UploadHint).FillWidth().TextCenter().FontSize(theme.Metrics.FontSizeS).Muted()
			}
		})
	})
	if !busy && panel.Clicked() {
		c.After(func() { a.chooseImportFile() })
	}
}

// importLocationTree paints the existing folder hierarchy as a tree so an import
// can target any folder, not just a top-level one. The first row keeps the ability
// to create a new top-level folder for content that has no home yet (environments
// and standalone collections).
func (a *App) importLocationTree(c ui.C) {
	s, theme := &a.importer, c.Theme()
	tree := &s.destTree
	tree.Key = func(i int) int { return s.destinations[i].key }
	tree.Node = func(i int) ui.TreeNode {
		d := s.destinations[i]
		return ui.TreeNode{Depth: d.depth, Branch: d.branch, Expanded: !s.destClosed[d.ownerID+"/"+d.id], Selected: d.ownerID == s.collectionID && d.id == s.folderID}
	}
	rowHeight := theme.Metrics.ControlHeight
	ui.Tree(c, tree, len(s.destinations), func(i int) string { return s.destinations[i].name }, func(i int) {
		d := s.destinations[i]
		rc := c.KeyInt(d.key)
		ui.Icon(rc, icons.Folder).Size(Space4, Space4).Color(theme.MutedForeground)
		ui.Text(rc, d.name).Grow(1).MinWidth(0).Ellipsis()
	}).Label(a.S.Import.SelectCollection).FillWidth().Height(float32(min(len(s.destinations), 5))*rowHeight+Space1).
		Border(1, theme.Border).Radius(theme.Metrics.RadiusControl)
	if i, ok := tree.Toggled(); ok {
		d := s.destinations[i]
		key := d.ownerID + "/" + d.id
		c.After(func() {
			if s.destClosed[key] {
				delete(s.destClosed, key)
			} else {
				s.destClosed[key] = true
			}
		})
	}
	if i, ok := tree.Chosen(); ok {
		d := s.destinations[i]
		c.After(func() { a.chooseDestination(d) })
	}
}

func (a *App) importError(err error, fallback string) string {
	var failure *importer.ParseError
	if errors.As(err, &failure) {
		return a.S.Import.ErrorMessage(failure.Code) + "\n" + failure.Path
	}
	return fallback
}

func (a *App) handleImportFileDrop(event gfx.FileDropEvent) gfx.EventResult {
	s := &a.importer
	targeted := s.open && !s.fileDropTarget.IsZero() && event.Target == s.fileDropTarget
	over := targeted && event.Phase == gfx.FileDropOver
	result := gfx.EventResult{Handled: over, Repaint: s.fileDropOver != over}
	s.fileDropOver = over
	if !targeted || event.Phase != gfx.FileDropDrop || len(event.Paths) == 0 {
		return result
	}
	if len(event.Paths) == 1 {
		s.loadImportFile(event.Paths[0])
	} else {
		s.err = a.S.Import.SingleFileOnly
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (a *App) chooseImportFile() {
	s := &a.importer
	if !s.open || s.loading || s.parsing || s.committing {
		return
	}
	s.filters = [3]app.FileFilter{
		{Name: a.S.Import.JSONFiles, Pattern: "*.json"},
		{Name: a.S.Import.HARFiles, Pattern: "*.har"},
		{Name: a.S.Import.AllFiles, Pattern: "*"},
	}
	filters := s.filters[:]
	if s.environmentHandoff != nil {
		filters[1] = filters[2]
		filters = filters[:2]
	}
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: a.S.Import.LoadFile, Filters: filters})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil || len(paths) == 0 {
		s.err = a.S.Import.FileError
		return
	}
	s.loadImportFile(paths[0])
}

func (s *importerState) loadImportFile(path string) {
	if s.read == nil {
		s.read = ui.NewEffectKeyed(readImportFile)
	}
	s.invalidateReview()
	s.file = &importFile{path: path}
	s.loading = true
}

func (a *App) reviewImport() {
	s := &a.importer
	if !s.open || s.loading || s.parsing || s.committing {
		return
	}
	s.invalidateReview()
	if len(s.content()) > importer.MaxInputBytes {
		s.err = a.S.Import.InputTooLarge
		return
	}
	if s.parse == nil {
		s.parse = ui.NewEffectKeyed(parseImport)
	}
	s.job = &importParseJob{input: s.content(), url: s.usesImportURL(), options: s.pathOptions()}
	s.parsing = true
}

func (a *App) importReview(c ui.C) {
	s, text := &a.importer, a.S.Import
	r := s.preview
	format := text.Curl
	switch r.Kind {
	case importer.KindNativeCollection:
		format = text.NativeCollection
	case importer.KindNativeEnvironment:
		format = text.NativeEnvironment
	case importer.KindPostman:
		format = text.PostmanCollection
	case importer.KindPostmanEnvironment:
		format = text.PostmanEnvironment
	case importer.KindHAR:
		format = text.HAR
	case importer.KindSwagger:
		format = text.SwaggerCollection
	case importer.KindOpenAPI:
		format = text.OpenAPICollection
	}
	name := text.NewRequest
	requests, folders, variables := 0, 0, 0
	if r.Collection != nil {
		name, variables = r.Collection.Name, len(r.Collection.Variables)
		requests, folders = importCounts(r.Collection.Items)
	}
	if r.Environment != nil {
		name, variables = r.Environment.Name, len(r.Environment.Variables)
	}
	if r.Request != nil {
		requests = 1
	}
	ui.Text(c, fmt.Sprintf(text.Format, format)).Bold()
	ui.Wrap(c, fmt.Sprintf(text.Destination, name)).FillWidth().MaxLines(2)
	ui.Text(c, fmt.Sprintf(text.Counts, requests, folders, variables))
	if s.environmentHandoff != nil {
		a.importEnvironmentReadiness(c, true)
	} else if r.Environment != nil {
		ui.Wrap(c, text.NewEntity).FillWidth().FontSize(c.Theme().Metrics.FontSizeS).Muted()
	} else if s.appendToCollection {
		ui.Wrap(c, fmt.Sprintf(text.AppendDestination, s.destLabel)).FillWidth()
		ui.Wrap(c, text.CurrentHelp).FillWidth().FontSize(c.Theme().Metrics.FontSizeS).Muted()
	} else {
		ui.Wrap(c, text.NewEntity).FillWidth().FontSize(c.Theme().Metrics.FontSizeS).Muted()
	}
	if s.canContinueWithEnvironment(r.Kind) {
		ui.Checkbox(c, &s.continueWithEnvironment, text.HandoffOptIn).Changed()
	}
	if len(r.Warnings) == 0 {
		ui.Wrap(c, text.NoWarnings).Color(c.Theme().Success).FillWidth()
		ui.Spacer(c).Grow(1)
		return
	}
	ui.Text(c, fmt.Sprintf(text.Warnings, len(r.Warnings))).Color(a.palette.Warning)
	if s.warnings == nil {
		s.warnings = &ui.ListState{NoTypeahead: true}
	}
	s.warnings.Label = func(i int) string { return text.WarningMessage(r.Warnings[i].Code) + " " + r.Warnings[i].Path }
	// List declares only visible rows, including when a bounded input produces
	// thousands of diagnostics. Each row has the list's stable index identity.
	ui.List(c, s.warnings, len(r.Warnings), func(row ui.ListRow) {
		warning := r.Warnings[row.Index]
		row.Element.PadY(Space1).Children(func() {
			ui.Column(row.C).FillWidth().Pad(Space2).Gap(Space1).Background(a.palette.TableHeader).Radius(c.Theme().Metrics.RadiusControl).Children(func() {
				ui.Wrap(row.C, text.WarningMessage(warning.Code)).FillWidth()
				ui.Wrap(row.C, warning.Path).FillWidth().FontSize(c.Theme().Metrics.FontSizeS).Muted()
			})
		})
	}).Label(fmt.Sprintf(text.Warnings, len(r.Warnings))).FillWidth().Grow(1).MinHeight(0).Scrollbars()
	ui.Checkbox(c, &s.acknowledged, text.Acknowledge).Changed()
}

func importCounts(items []model.Item) (requests, folders int) {
	for _, item := range items {
		if item.Type == model.ItemFolder {
			folders++
			r, f := importCounts(item.Items)
			requests, folders = requests+r, folders+f
		} else if item.Request != nil {
			requests++
		}
	}
	return
}

// performImport runs only after the confirmation paint, once, on the UI thread.
// Service writes are synchronous/atomic by contract. Failed writes keep review
// and input intact for retry; environment import never creates an empty entity.
func (a *App) performImport() {
	s := &a.importer
	if !s.open || !s.committing || s.preview == nil || s.reviewedInput != s.content() {
		return
	}
	s.committing = false
	r := s.preview
	if len(r.Warnings) > 0 && !s.acknowledged {
		return
	}
	s.err = ""
	if s.err = a.importDestinationError(*r); s.err != "" {
		return
	}
	title, name := a.S.Import.Success, ""
	switch {
	case r.Collection != nil:
		var col model.Collection
		var err error
		if s.appendToCollection {
			col, _ = a.Svc.Collections.Get(s.collectionID)
			// Append to copies: failed saves must not mutate a service's cached tree.
			auth := r.Collection.Auth
			if auth.Type == "" {
				auth.Type = model.AuthNone
			}
			folder := model.Item{ID: storage.NewID(), Type: model.ItemFolder, Name: r.Collection.Name, Auth: auth, Items: copyImportItems(r.Collection.Items)}
			items, ok := model.InsertItem(cloneImportTree(col.Items), s.folderID, folder)
			if !ok {
				s.err = a.S.Import.MissingDestination
				return
			}
			col.Items = items
			variables := make([]model.KV, 0, len(col.Variables)+len(r.Collection.Variables))
			variables = append(variables, col.Variables...)
			col.Variables = append(variables, r.Collection.Variables...)
			err = a.Svc.Collections.Save(col)
		} else {
			col, err = a.Svc.Collections.Import(*r.Collection)
		}
		if err != nil {
			s.err = a.S.Import.SaveError
			return
		}
		if s.canContinueWithEnvironment(r.Kind) && s.continueWithEnvironment {
			a.beginEnvironmentHandoff(col)
			return
		}
		name = col.Name
	case r.Environment != nil:
		env := *r.Environment
		env.Name = a.uniqueEnvironmentName(env.Name)
		env.ID, env.Version = storage.NewID(), model.SchemaVersion
		if err := a.Svc.Environments.Save(env); err != nil {
			s.err = a.S.Import.SaveError
			return
		}
		title, name = a.S.Import.EnvironmentSuccess, env.Name
	case r.Request != nil:
		request, collectionID := r.Request.Clone(), ""
		formatImportedCurlJSON(&request)
		if s.appendToCollection {
			collectionID = s.collectionID
			request.ID = ""
			var err error
			request, err = a.Svc.Collections.SaveRequest(collectionID, s.folderID, request)
			if err != nil {
				s.err = a.S.Import.SaveError
				return
			}
		}
		a.openImportedCurlRequest(request, collectionID)
		title = a.S.Import.RequestSuccess
	default:
		return
	}
	s.dismiss()
	s.input = ""
	s.fileName = ""
	a.Toast(title, name, ui.ToastSuccess)
}

// Recheck immediately before saving, so a deleted destination or a variable
// edited since review cannot silently change the meaning of imported requests.
func (a *App) importDestinationError(result importer.Result) string {
	if a.importer.environmentHandoff != nil || !a.importer.appendToCollection {
		return ""
	}
	col, ok := a.Svc.Collections.Get(a.importer.collectionID)
	if !ok {
		return a.S.Import.MissingDestination
	}
	if folder := a.importer.folderID; folder != "" {
		if parent := model.FindItem(col.Items, folder); parent == nil || parent.Type != model.ItemFolder {
			return a.S.Import.MissingDestination
		}
	}
	if result.Environment != nil {
		return "" // environments are stored independently of the folder tree.
	}
	if result.Collection != nil {
		if scope := result.Collection.EnvironmentScope; scope != nil && len(scope.Local) > 0 {
			return a.S.Import.CollectionEnvironmentDestination
		}
		type variable struct {
			value    string
			disabled bool
			conflict bool
		}
		existing := make(map[string]variable, len(col.Variables))
		for _, row := range col.Variables {
			prior, found := existing[row.Key]
			conflict := prior.conflict || found && (prior.value != row.Value || prior.disabled != row.Disabled)
			existing[row.Key] = variable{row.Value, row.Disabled, conflict}
		}
		for _, incoming := range result.Collection.Variables {
			if prior, found := existing[incoming.Key]; found && (prior.conflict || incoming.Value != prior.value || incoming.Disabled != prior.disabled) {
				return a.S.Import.VariableConflict
			}
		}
	}
	return ""
}

// cloneImportTree deep-copies an existing item tree, preserving every id, so an
// append can mutate a local copy without touching a service's cached collection.
func cloneImportTree(source []model.Item) []model.Item {
	items := make([]model.Item, len(source))
	for i, item := range source {
		item.Headers = append([]model.KV(nil), item.Headers...)
		if item.Request != nil {
			r := item.Request.Clone()
			item.Request = &r
		}
		if item.Items != nil {
			item.Items = cloneImportTree(item.Items)
		}
		items[i] = item
	}
	return items
}

func copyImportItems(source []model.Item) []model.Item {
	items := make([]model.Item, len(source))
	for i, item := range source {
		item.ID = storage.NewID()
		if item.Request != nil {
			r := item.Request.Clone()
			r.ID = item.ID
			item.Request = &r
		}
		if item.Items != nil {
			item.Items = copyImportItems(item.Items)
		}
		items[i] = item
	}
	return items
}
