package gui

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"github.com/apix/apix/internal/format"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/request"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

var downloadMIMEExtensions = map[string]string{
	"application/json":             "json",
	"application/ld+json":          "json",
	"application/problem+json":     "json",
	"text/json":                    "json",
	"application/xml":              "xml",
	"text/xml":                     "xml",
	"image/svg+xml":                "svg",
	"text/plain":                   "txt",
	"text/html":                    "html",
	"text/css":                     "css",
	"text/csv":                     "csv",
	"text/javascript":              "js",
	"application/javascript":       "js",
	"text/markdown":                "md",
	"text/event-stream":            "txt",
	"application/pdf":              "pdf",
	"application/zip":              "zip",
	"application/gzip":             "gz",
	"application/x-gzip":           "gz",
	"application/x-tar":            "tar",
	"application/x-7z-compressed":  "7z",
	"application/vnd.rar":          "rar",
	"application/x-rar-compressed": "rar",
	"application/msword":           "doc",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document": "docx",
	"application/vnd.ms-excel": "xls",
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         "xlsx",
	"application/vnd.ms-powerpoint":                                             "ppt",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": "pptx",
	"image/png":                "png",
	"image/jpeg":               "jpg",
	"image/gif":                "gif",
	"image/webp":               "webp",
	"image/bmp":                "bmp",
	"image/x-icon":             "ico",
	"image/vnd.microsoft.icon": "ico",
	"audio/mpeg":               "mp3",
	"audio/wav":                "wav",
	"audio/x-wav":              "wav",
	"audio/ogg":                "ogg",
	"video/mp4":                "mp4",
	"video/webm":               "webm",
	"application/octet-stream": "bin",
}

func requestDownloadSaveOptions(title, fallbackName, allFilesLabel string, resp *model.Response, requestURL string) app.SaveFileOptions {
	name := requestDownloadFilename(fallbackName, resp, requestURL)
	ext := cleanDownloadExt(filepath.Ext(name))
	var filters []app.FileFilter
	if ext != "" {
		filters = append(filters, app.FileFilter{
			Name:    strings.ToUpper(ext),
			Pattern: "*." + ext,
		})
	}
	if allFilesLabel != "" {
		filters = append(filters, app.FileFilter{
			Name:    allFilesLabel,
			Pattern: "*.*",
		})
	}
	return app.SaveFileOptions{
		Title:            title,
		SuggestedName:    name,
		DefaultExtension: ext,
		Filters:          filters,
	}
}

func requestDownloadFilename(fallbackName string, resp *model.Response, requestURL string) string {
	if resp != nil {
		if name := parseContentDispositionFilename(resp.Header("Content-Disposition")); name != "" {
			return name
		}
	}
	contentType := ""
	respURL := ""
	if resp != nil {
		contentType = resp.Header("Content-Type")
		respURL = resp.URL
	}
	ext := downloadExtensionFromContentType(contentType)
	fallbackStem, fallbackExt := splitDownloadFallback(fallbackName)
	if ext == "" {
		ext = fallbackExt
	}
	urlName := urlDownloadFilename(respURL)
	if urlName == "" {
		urlName = urlDownloadFilename(requestURL)
	}
	if urlName != "" {
		if hasDownloadExtension(urlName) {
			return urlName
		}
		if ext != "" {
			return urlName + "." + ext
		}
		return urlName
	}
	if ext != "" {
		return fallbackStem + "." + ext
	}
	if fallbackName != "" {
		return fallbackName
	}
	return "response.bin"
}

func parseContentDispositionFilename(header string) string {
	header = strings.TrimSpace(header)
	if header == "" {
		return ""
	}
	if _, params, err := mime.ParseMediaType(header); err == nil {
		if name := sanitizeDownloadFilename(params["filename"]); name != "" {
			return name
		}
	}
	var star, plain string
	for _, part := range strings.Split(header, ";") {
		part = strings.TrimSpace(part)
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		value = strings.Trim(value, `"'`)
		switch key {
		case "filename*":
			if decoded := decodeRFC5987(value); decoded != "" {
				star = decoded
			}
		case "filename":
			if value != "" {
				plain = value
			}
		}
	}
	if name := sanitizeDownloadFilename(star); name != "" {
		return name
	}
	return sanitizeDownloadFilename(plain)
}

func decodeRFC5987(value string) string {
	first := strings.IndexByte(value, '\'')
	if first < 0 {
		if unescaped, err := url.PathUnescape(value); err == nil {
			return unescaped
		}
		return value
	}
	rest := value[first+1:]
	second := strings.IndexByte(rest, '\'')
	if second < 0 {
		return value
	}
	encoded := rest[second+1:]
	if unescaped, err := url.PathUnescape(encoded); err == nil {
		return unescaped
	}
	return encoded
}

func urlDownloadFilename(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || strings.Contains(rawURL, "{{") {
		return ""
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	trimmed := strings.TrimRight(parsed.Path, "/")
	if trimmed == "" {
		return ""
	}
	return sanitizeDownloadFilename(path.Base(trimmed))
}

func sanitizeDownloadFilename(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	normalized := strings.ReplaceAll(raw, "\\", "/")
	if idx := strings.LastIndexByte(normalized, '/'); idx >= 0 {
		normalized = normalized[idx+1:]
	}
	var b strings.Builder
	b.Grow(len(normalized))
	for _, r := range normalized {
		if r < 0x20 || r == 0x7f || unicode.IsControl(r) {
			continue
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.TrimLeft(b.String(), " ")
	clean = strings.TrimRight(clean, ". ")
	if clean == "" || clean == "." || clean == ".." {
		return ""
	}
	return clean
}

func downloadExtensionFromContentType(contentType string) string {
	contentType = strings.TrimSpace(contentType)
	if contentType == "" {
		return ""
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType, _, _ = strings.Cut(contentType, ";")
		mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	} else {
		mediaType = strings.ToLower(mediaType)
	}
	if ext, ok := downloadMIMEExtensions[mediaType]; ok {
		return ext
	}
	if strings.HasSuffix(mediaType, "+json") {
		return "json"
	}
	if strings.HasSuffix(mediaType, "+xml") {
		return "xml"
	}
	if exts, err := mime.ExtensionsByType(mediaType); err == nil {
		best := ""
		for _, candidate := range exts {
			ext := cleanDownloadExt(candidate)
			if ext == "" {
				continue
			}
			if best == "" || len(ext) < len(best) {
				best = ext
			}
		}
		if best != "" {
			return best
		}
	}
	return ""
}

func splitDownloadFallback(fallbackName string) (string, string) {
	fallbackName = sanitizeDownloadFilename(fallbackName)
	if fallbackName == "" {
		return "response", "bin"
	}
	ext := cleanDownloadExt(filepath.Ext(fallbackName))
	if ext == "" {
		return fallbackName, "bin"
	}
	stem := strings.TrimSuffix(fallbackName, "."+ext)
	if stem == "" {
		return "response", ext
	}
	return stem, ext
}

func hasDownloadExtension(name string) bool {
	ext := cleanDownloadExt(filepath.Ext(name))
	if ext == "" {
		return false
	}
	hasLetter := false
	for i := 0; i < len(ext); i++ {
		c := ext[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			hasLetter = true
			break
		}
	}
	return hasLetter && len(name) > len(ext)+1
}

func cleanDownloadExt(ext string) string {
	ext = strings.TrimPrefix(strings.TrimSpace(ext), ".")
	if ext == "" || len(ext) > 12 {
		return ""
	}
	for i := 0; i < len(ext); i++ {
		c := ext[i]
		isLetter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		isDigit := c >= '0' && c <= '9'
		if !isLetter && !isDigit {
			return ""
		}
	}
	return strings.ToLower(ext)
}

type requestTransferSnapshot struct {
	response model.Response
	progress request.DownloadProgress
	pending  bool
	active   bool
}

type requestTransferChoice struct {
	path string
	err  error
}

type requestTransferMailbox struct {
	mu     sync.Mutex
	ready  chan struct{}
	choice chan requestTransferChoice
	view   requestTransferSnapshot
	closed bool
}

func (m *requestTransferMailbox) notify() {
	select {
	case m.ready <- struct{}{}:
	default:
	}
}

func (m *requestTransferMailbox) confirm(ctx context.Context, response model.Response, total int64) (string, error) {
	m.mu.Lock()
	if m.closed || ctx.Err() != nil {
		m.mu.Unlock()
		return "", context.Canceled
	}
	m.view = requestTransferSnapshot{response: response, progress: request.DownloadProgress{Total: total}, pending: true}
	m.notify()
	m.mu.Unlock()
	select {
	case <-ctx.Done():
		m.release()
		return "", ctx.Err()
	case choice := <-m.choice:
		return choice.path, choice.err
	}
}

func (m *requestTransferMailbox) publish(progress request.DownloadProgress) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.closed {
		m.view.pending, m.view.active, m.view.progress = false, true, progress
		m.notify()
	}
}

func (m *requestTransferMailbox) snapshot() requestTransferSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.view
}

func (m *requestTransferMailbox) choose(path string, err error) {
	select {
	case m.choice <- requestTransferChoice{path: path, err: err}:
	default:
	}
}

func (m *requestTransferMailbox) release() {
	m.mu.Lock()
	m.closed, m.view.pending = true, false
	m.notify()
	m.mu.Unlock()
	m.choose("", context.Canceled)
}

type requestTransferState struct {
	mailbox  *requestTransferMailbox
	view     requestTransferSnapshot
	sequence int
	choosing bool
	wake     *ui.EffectState[struct{}, int]
	pick     *ui.EffectState[string, *requestDownloadPick]
	pickJob  *requestDownloadPick
}

func newRequestTransferState() *requestTransferState {
	m := &requestTransferMailbox{ready: make(chan struct{}, 1), choice: make(chan requestTransferChoice, 1)}
	return &requestTransferState{mailbox: m,
		wake: ui.NewEffect[struct{}, int](func(ctx context.Context) (struct{}, error) {
			select {
			case <-ctx.Done():
				return struct{}{}, ctx.Err()
			case <-m.ready:
				return struct{}{}, nil
			}
		}),
		pick: ui.NewEffectKeyed(func(ctx context.Context, job *requestDownloadPick) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return app.SaveFile(job.options)
		}),
	}
}

func (a *App) declareRequestTransfer(c ui.C, t *Tab) {
	s := a.requestTab(t).transfer
	if s == nil || s.mailbox != t.job.transfer {
		return
	}
	if _, _, ok := s.wake.Take(); ok {
		s.sequence++
	}
	s.view = s.mailbox.snapshot()
	ui.Effect(c.Part("download-progress"), s.wake, s.sequence)
	if s.pickJob != nil {
		ui.Effect(c.Part("download-location"), s.pick, s.pickJob)
		if path, err, ok := s.pick.Take(); ok {
			s.pickJob = nil
			if errors.Is(err, app.ErrCanceled) || err == nil && path == "" {
				err = context.Canceled
			}
			s.mailbox.choose(path, err)
		}
	}
}

func (a *App) responseTransfer(c ui.C, t *Tab) bool {
	s := a.requestTab(t).transfer
	if s == nil || !t.Sending || !s.view.pending && !s.view.active {
		return false
	}
	labels, theme := a.S.Response, c.Theme()
	ui.Column(c).FillWidth().MaxWidth(Space6 * 24).Gap(Space3).Children(func() {
		if s.view.pending {
			ui.Text(c, labels.LargeDownload).Bold()
			name := requestDownloadFilename(a.S.Request.DownloadName, &s.view.response, t.Request.URL)
			ui.Text(c, name).FillWidth().Ellipsis().Hit(ui.ID(c.Key("download-filename")), name).Tooltip(name)
			message := fmt.Sprintf(labels.LargeDownloadUnknown, format.ByteSize(request.DefaultMaxBodyBytes))
			if s.view.progress.Total > 0 {
				message = fmt.Sprintf(labels.LargeDownloadKnown, format.ByteSize(s.view.progress.Total))
			}
			ui.Wrap(c, message).FillWidth().Muted()
			if s.choosing {
				ui.Text(c, labels.DownloadChoosing).Muted()
			} else {
				ui.Row(c).Gap(Space2).Children(func() {
					if ui.Button(c.Key("download-confirm"), labels.DownloadConfirm).Icon(icons.Download).Clicked() {
						s.choosing = true
						s.pickJob = &requestDownloadPick{options: requestDownloadSaveOptions(labels.DownloadConfirm, a.S.Request.DownloadName, a.S.Request.DownloadAllFiles, &s.view.response, t.Request.URL)}
					}
					if ui.Button(c.Key("download-decline"), a.S.Request.Cancel).Outline().Clicked() {
						a.Cancel(t)
					}
				})
			}
			return
		}
		ui.Text(c, labels.DownloadProgress).Bold()
		progress := s.view.progress
		detail := format.ByteSize(progress.Received)
		var fraction float32
		if progress.Total > 0 {
			fraction = min(float32(progress.Received)/float32(progress.Total), 1)
			detail = fmt.Sprintf("%s / %s · %d%%", detail, format.ByteSize(progress.Total), int(fraction*100))
		}
		ui.Text(c, detail).Mono().Muted()
		bar := ui.Progress(c, fraction).FillWidth().Label(labels.DownloadProgress)
		if progress.Total <= 0 {
			bar.Indeterminate()
		}
		if ui.Button(c.Key("download-cancel"), a.S.Request.Cancel).Outline().Clicked() {
			a.Cancel(t)
		}
		ui.Wrap(c, requestDownloadFilename(a.S.Request.DownloadName, &s.view.response, t.Request.URL)).FillWidth().Color(theme.MutedForeground)
	})
	return true
}
