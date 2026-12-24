package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/apix/apix/internal/format"
	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const (
	responseDisplayLimit = 2 * 1024 * 1024
	responseSortLimit    = 500 * 1024
)

var responseSections = []responseSection{responseBody, responseHeaders, responseTests, responseNetlog, responseTimeline, responseCookies, responseLifecycle, responseExample}

// responseMetricsWidth reserves the status, duration and size columns so the
// tabs keep their positions when a response arrives.
const responseMetricsWidth = Space6 * 12

// responseTabMinWidth keeps the longest label and its count badge readable.
const responseTabMinWidth = Space6 * 2

var responseStreamSections = []responseSection{responseEvents, responseHeaders, responseTests, responseNetlog, responseTimeline}
var responseLanguages = []responseMode{
	responseJSON, responseXML, responseHTML, responseYAML, responseJavaScript,
	responseMarkdown, responseRaw, responseHex, responseBase64,
}

type responseSection int

const (
	responseBody responseSection = iota
	responseHeaders
	responseCookies
	responseNetlog
	responseTimeline
	responseTests
	responseEvents
	responseLifecycle
	responseExample
)

type responseMode int

const (
	responseJSON responseMode = iota
	responseXML
	responseHTML
	responseYAML
	responseJavaScript
	responseMarkdown
	responseRaw
	responseHex
	responseBase64
)

type responseImageMode int

const (
	imageFit responseImageMode = iota
	imageFill
	imageStretch
	imageTile
	imageOriginal
)

var responseImageModes = []responseImageMode{
	imageFit, imageFill, imageStretch, imageTile, imageOriginal,
}

var responseEncodings = []format.BodyEncoding{
	format.EncodingAuto,
	format.EncodingUTF8,
	format.EncodingGBK,
	format.EncodingGB18030,
	format.EncodingBig5,
	format.EncodingISO88591,
	format.EncodingShiftJIS,
	format.EncodingEUCKR,
	format.EncodingUTF16LE,
	format.EncodingUTF16BE,
}

// responseView keeps each request tab's selection and most recent immutable
// response. Repainting, switching sections or visiting another tab reuses it.
type responseView struct {
	preparing                       *ui.EffectState[jsonPreview, jsonPreviewKey]
	tabsOpen, moreOpen, copied      bool
	sectionArrival                  panelArrival[responseSection]
	metricsArrival                  panelArrival[*model.Response]
	section                         responseSection
	mode                            responseMode
	encoding                        format.BodyEncoding
	preparedEncoding                format.BodyEncoding
	imageMode                       responseImageMode
	jsonCompact                     bool
	showImage, showHTML             bool
	source                          *model.Response
	decodedBody                     []byte
	displayLimit, jsonIndent        int
	raw, pretty, duration, size     string
	rawLimited, prettyLimited       bool
	json, xml, completeJSON         bool
	compact                         string
	compactTokens                   [][]format.Token
	compactLimited                  bool
	testsCount                      int
	testsPattern, testsLabel        string
	rawTokens, prettyTokens         [][]format.Token
	hexText, b64Text                string
	langReady                       bool
	langMode                        responseMode
	langTokens                      [][]format.Token
	sortKeys, sortLimited           bool
	sortedReady, sortedLimited      bool
	sorted                          string
	sortedTokens                    [][]format.Token
	displayMode                     responseMode
	displayCompact                  bool
	code                            responseCodeView
	wrap, find                      bool
	query, searched, searchBody     string
	findOptions, searchedOptions    responseFindOptions
	invalidRegex                    bool
	matches                         []text.Span
	match                           int
	count, countPattern             string
	countIndex, countTotal          int
	findKey                         func(gfx.KeyEvent) gfx.EventResult
	previewText                     string
	previewHTML                     bool
	previewImage, previewTile       gfx.Bitmap
	exampleCode                     responseCodeView
	cookieExpires                   []string
	headerRows, cookieRows          ui.TableRows
	headerTable, cookieTable        ui.TableState
	netlogTab                       int
	netlogReqTable, netlogRespTable ui.TableState
}

// responseState is the response viewer's UI state. Owned by the response PR.
type responseState struct {
	views map[int]*responseView
}

// prepare runs when the shell installs a new response pointer or display settings/encoding change.
func (v *responseView) prepare(r *model.Response, limit, indent int) {
	fresh := v.source != r
	if fresh || v.encoding == "" {
		v.encoding = format.EncodingAuto
	}
	if !fresh && v.displayLimit == limit && v.jsonIndent == indent && v.preparedEncoding == v.encoding {
		return
	}
	v.source, v.displayLimit, v.jsonIndent = r, limit, indent
	v.preparedEncoding = v.encoding
	decoded := format.DecodeResponseBody(r.Body, r.Header("Content-Type"), r.Header("Content-Encoding"), v.encoding)
	body := decoded.Body
	v.decodedBody = body
	v.hexText, v.b64Text = "", ""
	v.langReady, v.langTokens = false, nil
	v.completeJSON = false
	v.preparing = nil
	v.compact, v.compactTokens, v.compactLimited = "", nil, false
	v.sortLimited = len(body) > responseSortLimit
	v.sortedReady, v.sortedLimited = false, false
	v.sorted, v.sortedTokens = "", nil
	v.raw, v.rawLimited = responseDisplayText(string(body), limit)
	v.pretty, v.prettyLimited = v.raw, v.rawLimited
	// Format the received body before limiting its display, so a large valid
	// JSON or XML response still shows an indented prefix in Pretty mode.
	// Invalid or incomplete payloads fall back to the original text.
	v.json = format.IsJSON(r.Header("Content-Type"), body)
	v.xml = !v.json && format.IsXML(r.Header("Content-Type"), body)
	v.duration, v.size = format.Duration(r.Duration), format.ByteSize(r.Size)
	switch {
	case v.json:
		v.rawTokens, v.prettyTokens = nil, nil
		if len(body) > 512*1024 {
			v.preparing = ui.NewEffectKeyed(buildJSONPreview).Sequential()
			v.pretty, _ = responseDisplayText(v.raw, 8*1024)
		} else if pretty, err := format.PrettyJSON(body, strings.Repeat(" ", indent)); err == nil {
			v.completeJSON = !r.Truncated
			v.pretty, v.prettyLimited = responseDisplayText(pretty, limit)
			if !v.prettyLimited {
				v.prettyTokens = format.TokenizeJSONDraft(v.pretty)
			}
		}
	case v.xml:
		if pretty, err := format.PrettyXML(body); err == nil {
			v.pretty, v.prettyLimited = responseDisplayText(pretty, limit)
		}
		if v.rawLimited && format.ValidXML(body) {
			v.rawTokens = format.TokenizeXMLDraft(v.raw)
		} else {
			v.rawTokens = format.TokenizeXML(v.raw)
		}
		v.prettyTokens = v.rawTokens
		if v.pretty != v.raw {
			if v.prettyLimited {
				v.prettyTokens = format.TokenizeXMLDraft(v.pretty)
			} else {
				v.prettyTokens = format.TokenizeXML(v.pretty)
			}
		}
	default:
		v.rawTokens = nil
		v.prettyTokens = nil
	}
	if fresh {
		v.jsonCompact = false
		v.showImage, v.showHTML = false, false
		v.mode = responseRaw
		switch {
		case v.json:
			v.mode = responseJSON
		case v.xml:
			v.mode = responseXML
		default:
			contentType := strings.ToLower(r.Header("Content-Type"))
			if strings.HasPrefix(contentType, "text/html") {
				v.mode = responseHTML
			}
		}
	} else if v.jsonCompact && !v.completeJSON {
		v.jsonCompact = false
	}
	v.code = responseCodeView{}
	v.searchBody = ""
	v.searched = ""
	v.matches = nil
	v.match = 0
	v.previewText, v.previewImage, v.previewTile = "", gfx.Bitmap{}, gfx.Bitmap{}
	contentType := strings.ToLower(r.Header("Content-Type"))
	v.previewHTML = strings.HasPrefix(contentType, "text/html")
	if v.previewHTML {
		v.previewText = guiDisplayText(format.HTMLText(v.raw))
	} else if strings.HasPrefix(contentType, "image/") {
		v.previewImage = responseImage(decoded.Decompressed)
		if fresh && len(v.previewImage.Pix) > 0 {
			v.showImage = true
		}
	}
	v.cookieExpires = make([]string, len(r.Cookies))
	for i, cookie := range r.Cookies {
		if !cookie.Expires.IsZero() {
			v.cookieExpires[i] = cookie.Expires.UTC().Format(time.RFC3339)
		}
	}
	v.headerRows = make(ui.TableRows, len(r.Headers))
	for i, header := range r.Headers {
		v.headerRows[i] = []string{header.Key, header.Value}
	}
	if v.findKey == nil {
		v.findKey = v.onFindKey
	}
}

// Sorted text is cached separately to keep received bytes and their order intact.
func (v *responseView) displayedBody() (string, [][]format.Token, bool) {
	switch v.mode {
	case responseRaw:
		return v.raw, nil, v.rawLimited
	case responseHex:
		if v.hexText == "" && len(v.source.Body) > 0 {
			v.hexText = format.HexDump(v.source.Body[:min(len(v.source.Body), v.displayLimit)])
		}
		return v.hexText, nil, len(v.source.Body) > v.displayLimit
	case responseBase64:
		if v.b64Text == "" && len(v.source.Body) > 0 {
			v.b64Text = format.Base64Text(v.source.Body[:min(len(v.source.Body), v.displayLimit)])
		}
		return v.b64Text, nil, len(v.source.Body) > v.displayLimit
	case responseHTML:
		return v.raw, v.languageTokens(responseHTML, format.TokenizeHTML), v.rawLimited
	case responseYAML:
		return v.raw, v.languageTokens(responseYAML, format.TokenizeYAML), v.rawLimited
	case responseJavaScript:
		return v.raw, v.languageTokens(responseJavaScript, format.TokenizeJavaScript), v.rawLimited
	case responseMarkdown:
		return v.raw, v.languageTokens(responseMarkdown, format.TokenizeMarkdown), v.rawLimited
	case responseXML:
		if v.xml {
			return v.pretty, v.prettyTokens, v.prettyLimited
		}
		return v.raw, v.languageTokens(responseXML, format.TokenizeXMLDraft), v.rawLimited
	}
	if v.json && v.jsonCompact {
		if v.compact == "" {
			var buf bytes.Buffer
			if err := json.Compact(&buf, v.decodedBody); err != nil {
				return v.raw, v.rawTokens, v.rawLimited
			}
			v.compact, v.compactLimited = responseDisplayText(buf.String(), v.displayLimit)
			v.compactTokens = format.TokenizeJSON(v.compact)
		}
		return v.compact, v.compactTokens, v.compactLimited
	}
	if !v.json {
		return v.raw, v.languageTokens(responseJSON, format.TokenizeJSONDraft), v.rawLimited
	}
	if !v.sortKeys || v.sortLimited {
		return v.pretty, v.prettyTokens, v.prettyLimited
	}
	if !v.sortedReady {
		v.sortedReady = true
		v.sorted, v.sortedTokens, v.sortedLimited = v.pretty, v.prettyTokens, v.prettyLimited
		if sorted, err := format.SortedJSON(v.decodedBody, strings.Repeat(" ", v.jsonIndent)); err == nil {
			v.sorted, v.sortedLimited = responseDisplayText(sorted, v.displayLimit)
			v.sortedTokens = format.TokenizeJSON(v.sorted)
		}
	}
	return v.sorted, v.sortedTokens, v.sortedLimited
}

func (v *responseView) languageTokens(mode responseMode, build func(string) [][]format.Token) [][]format.Token {
	if !v.langReady || v.langMode != mode {
		v.langReady = true
		v.langMode = mode
		v.langTokens = build(v.raw)
	}
	return v.langTokens
}

// responseImage converts standard-library image formats to Viva's immutable
// premultiplied BGRA bitmap once. Bound decoded dimensions before allocating.
func responseImage(body []byte) gfx.Bitmap {
	config, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 16*1024*1024 {
		return gfx.Bitmap{}
	}
	source, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return gfx.Bitmap{}
	}
	w, h := config.Width, config.Height
	pixels := make([]byte, w*h*4)
	bounds := source.Bounds()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, a := source.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			i := (y*w + x) * 4
			pixels[i], pixels[i+1], pixels[i+2], pixels[i+3] = byte(b>>8), byte(g>>8), byte(r>>8), byte(a>>8)
		}
	}
	return gfx.Bitmap{Pix: pixels, Width: w, Height: h, Stride: w * 4}
}

func responseDisplayKB(limit int) int {
	if limit <= 0 {
		return responseDisplayLimit / 1024
	}
	return min(limit, maxResponseDisplayKB)
}

func responseDisplayText(value string, limit int) (string, bool) {
	limited := len(value) > limit
	if limited {
		end := limit
		for end > 0 && !utf8.RuneStart(value[end]) {
			end--
		}
		value = strings.Clone(value[:end])
	}
	value = guiDisplayText(value)
	if len(value) <= limit {
		return value, limited
	}
	end := limit
	for end > 0 && !utf8.RuneStart(value[end]) {
		end--
	}
	return strings.Clone(value[:end]), true
}

func (a *App) pruneResponseViews() {
	for id := range a.response.views {
		open := false
		for _, tab := range a.tabs {
			if tab.ID == id {
				open = true
				break
			}
		}
		if !open {
			delete(a.response.views, id)
		}
	}
}

func (a *App) responsePending(c ui.C, t *Tab) {
	if t.Response == nil && !t.Sending && (len(t.Tests) > 0 || len(a.scriptTab(t).logs) > 0) {
		a.scriptFailurePane(c, t)
		return
	}
	ui.Column(c).Fill().Pad(Space3).Gap(Space2).Children(func() {
		if a.responseTransfer(c, t) {
			return
		}
		switch {
		case t.sse != nil && t.sse.status != 0:
			a.responseSSE(c, t)
		case t.Sending:
			ui.Row(c).Gap(Space2).Items(ui.Center).Children(func() {
				ui.Spinner(c)
				ui.Text(c, a.S.Response.Sending).Muted()
			})
		case t.Err == context.Canceled.Error():
			ui.Row(c).Gap(Space2).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.Ban).Size(Space4, Space4).Color(c.Theme().MutedForeground)
				ui.Text(c, a.S.Response.Canceled).Muted()
			})
		case t.Err != "":
			ui.Scroll(c).FillWidth().Grow(1).Scrollbars().Children(func() {
				theme := c.Theme()
				ui.Column(c).FillWidth().Pad(Space4).Gap(Space2).Radius(themes.RadiusCard).
					Background(theme.Danger.WithAlpha(0.07)).Border(1, theme.Danger.WithAlpha(0.20)).Children(func() {
					ui.Row(c).Gap(Space2).Items(ui.Center).Children(func() {
						ui.Icon(c, icons.CircleX).Size(Space4, Space4).Color(theme.Danger)
						ui.Text(c, a.S.Response.ErrorTitle).Bold().Color(theme.Danger)
					})
					message := t.Err
					if t.failedRedirects != nil {
						message = i18n.ResponseRedirectsFor(a.S.Lang).RequestFailed
					}
					ui.Paragraph(c, message, 0).FillWidth().Color(theme.Danger)
					if len(t.missingURLVars) > 0 {
						if ui.Button(c.Key("open-variables"), a.S.Request.CheckVariables).Icon(icons.Variable).Small().Outline().Clicked() {
							a.varPanelOpen, a.snippetsOpen = true, false
							a.varPanel.scope = "used"
							a.varPanel.refreshSeq++
							a.closeRequestInspector(c)
						}
					}
					if t.ErrDetail != "" && t.ErrDetail != message {
						ui.Paragraph(c, t.ErrDetail, 0).FillWidth().Color(theme.Danger).FontSize(theme.Metrics.FontSizeS)
					}
					if t.failedRedirects != nil {
						a.responseRedirects(c.Key("failed-redirects"), t.failedRedirects)
					}
				})
			})
		default:
			ui.Column(c).Fill().Center().Gap(Space2).Children(func() {
				theme := c.Theme()
				ui.Row(c).Size(Space6+Space4, Space6+Space4).Radius(gfx.RadiusFull).Background(theme.Accent).
					Center().Children(func() { ui.Icon(c, icons.Send).Size(Space4+Space1, Space4+Space1).Color(theme.Primary) })
				shortcut := "Ctrl+Enter"
				if a.Platform == "darwin" {
					shortcut = "⌘+Enter"
				}
				ui.Text(c, a.S.Response.EmptyTitle).Weight(themes.WeightSemibold).FontSize(themes.FontSection(theme.Metrics))
				ui.Paragraph(c, a.S.Response.EmptyHint, 0).Muted().TextCenter()
				ui.Row(c).Gap(Space2).Items(ui.Center).Children(func() {
					ui.Text(c, a.S.Response.EmptySend).FontSize(theme.Metrics.FontSizeS).Muted()
					shortcutChip(c, shortcut)
				})
			})
		}
	})
}

func (a *App) responsePane(c ui.C, t *Tab) {
	streaming := t.sse != nil && t.sse.status != 0
	ready := t.Response != nil && (streaming || !t.Sending && t.Err == "")
	if a.response.views == nil {
		a.response.views = make(map[int]*responseView)
	}
	v := a.response.views[t.ID]
	if v == nil {
		v = &responseView{}
		a.response.views[t.ID] = v
	}
	sections := responseSections
	if streaming {
		sections = responseStreamSections
		if !slices.Contains(sections, v.section) {
			v.section = responseEvents
		}
	} else if v.section == responseEvents {
		v.section = responseBody
	}
	if ready {
		settings := a.Svc.Settings.Get()
		kb := t.Request.Options.ResponseDisplayKB
		if kb == 0 {
			kb = settings.ResponseDisplayKB
		}
		v.prepare(t.Response, responseDisplayKB(kb)*1024, settings.JSONIndentWidth())
		if v.preparing != nil {
			key := jsonPreviewKey{v.source, v.displayLimit, v.jsonIndent, v.encoding}
			ui.Effect(c.Key("json-preview"), v.preparing, key)
			if preview, err, done := v.preparing.Take(); done {
				v.installPreview(preview, err)
			}
		}
	}
	if v.testsPattern != a.S.Response.TestsCount || v.testsCount != len(t.Tests) {
		v.testsPattern, v.testsCount = a.S.Response.TestsCount, len(t.Tests)
		v.testsLabel = fmt.Sprintf(v.testsPattern, v.testsCount)
	}
	theme := c.Theme()
	labels := &a.S.Response
	ui.Row(c).FillWidth().Height(TabBarHeight).Shrink(0).PadX(Space3).Gap(Space2).Items(ui.Center).
		Background(theme.Card).Children(func() {
		a.responseTabs(c, v, sections, ready)
		metrics := ui.Row(c).MaxWidth(responseMetricsWidth).Shrink(0).Justify(ui.End).Gap(Space2).Items(ui.Center)
		v.metricsArrival.paint(c.Key("response-metrics-arrival"), metrics, t.Response)
		metrics.Children(func() {
			a.responseMetrics(c, t, v, ready)
		})
	})
	ui.Column(c).FillWidth().Basis(0).Grow(1).MinHeight(0).Clip().Children(func() {
		if !ready && !streaming && v.section != responseTests && v.section != responseNetlog && v.section != responseExample {
			a.responsePending(c, t)
			return
		}
		if ready && !streaming && t.Response.Truncated {
			ui.Paragraph(c, labels.Truncated, 0).Pad(Space2).Color(a.palette.Warning)
		}
		if v.section == responseBody {
			if ready && t.Response.DownloadedFile != "" {
				ui.Column(c).FillWidth().Pad(Space3).Gap(Space2).Children(func() {
					ui.Text(c, labels.DownloadComplete).Bold().Color(c.Theme().Success)
					ui.Wrap(c, labels.DownloadedBody).FillWidth().Muted()
					ui.Wrap(c, t.Response.DownloadedFile).FillWidth()
				})
				return
			}
			a.responseBodyView(c, t, v)
			return
		}
		panel := ui.Column(c).FillWidth().Basis(0).Grow(1).MinWidth(0).MinHeight(0).Pad(Space3).Gap(Space2)
		v.sectionArrival.paint(c.Key("response-section-arrival"), panel, v.section)
		panel.Children(func() {
			switch v.section {
			case responseEvents:
				a.responseSSE(c, t)
			case responseHeaders:
				if !ready {
					ui.Text(c, labels.NoHeaders).Muted()
					return
				}
				ui.Column(c).FillWidth().Basis(0).Grow(1).MinHeight(0).Children(func() {
					a.responseHeaderTable(c, v)
				})
			case responseCookies:
				a.responseCookieTable(c, v)
			case responseNetlog:
				a.responseNetlogView(c, t, v)
			case responseTimeline:
				if !ready {
					ui.Text(c, labels.NoTimeline).Muted()
					return
				}
				a.responseTimelineChart(c, v)
			case responseLifecycle:
				a.responseLifecycleView(c, t)
			case responseTests:
				a.testsSection(c, t)
			case responseExample:
				a.responseExampleView(c, t, v)
			}
		})
	})
}

func responseSectionCount(v *responseView, section responseSection) int {
	if v.source == nil {
		return 0
	}
	switch section {
	case responseHeaders:
		return len(v.source.Headers)
	case responseCookies:
		return len(v.source.Cookies)
	}
	return 0
}

func (a *App) responseMetrics(c ui.C, t *Tab, v *responseView, ready bool) {
	if !ready {
		return
	}
	if t.Response.StatusCode > 0 {
		a.responseStatusHover(c, t.Response)
		ui.Divider(c).Vertical().Height(Space3)
	}
	a.responseDurationHover(c, t.Response, v.duration)
	ui.Divider(c).Vertical().Height(Space3)
	a.responseSizeHover(c, t.Response, v.size)
	ui.Divider(c).Vertical().Height(Space3)
	a.responseNetworkHover(c, t.Response)
}

func (a *App) responseStatusHover(c ui.C, response *model.Response) {
	theme, canvas := c.Theme(), c.Canvas()
	size := theme.Metrics.FontSizeS
	code := response.StatusCode
	status := response.Status
	if status == "" {
		status = strings.TrimSpace(fmt.Sprintf("%d %s", code, http.StatusText(code)))
	}
	color := a.palette.StatusColor(theme, code)
	badge := ui.Text(c, status).FontSize(size).Weight(gfx.WeightMedium).Color(color).
		MaxWidth(Space6 * 8).PadX(Space2).Radius(gfx.RadiusFull).
		Background(color.WithAlpha(0.12)).Ellipsis().Shrink(0)
	currentDesc := i18n.HTTPStatusDescription(a.S.Lang, code)
	otherTitle := a.S.Response.OtherStatusCodes
	otherCodes := [...]int{200, 301, 400, 404, 500}
	var otherDescs [len(otherCodes)]string
	width := max(
		canvas.TextWidthWeight(status, size, gfx.WeightBold),
		canvas.TextWidth(currentDesc, size),
		canvas.TextWidthWeight(otherTitle, size, gfx.WeightBold),
	)
	for i, other := range otherCodes {
		if other == code {
			continue
		}
		otherDescs[i] = i18n.HTTPStatusDescription(a.S.Lang, other)
		rowWidth := canvas.TextWidthStyle(strconv.Itoa(other), gfx.TextStyle{Size: size, Mono: true}) +
			Space2 + canvas.TextWidth(otherDescs[i], size)
		width = max(width, rowWidth)
	}
	width = min(width, Space6*11) + 2*Space2 + Space1
	a.responseHoverCard(c, badge, "status", status, width, func() {
		ui.Wrap(c, currentDesc).FontSize(size).Muted().FillWidth()
		ui.Divider(c)
		ui.Text(c, otherTitle).FontSize(size).Bold()
		for i, other := range otherCodes {
			if other == code {
				continue
			}
			ui.Row(c.KeyInt(other)).FillWidth().Gap(Space2).Items(ui.Start).Children(func() {
				ui.Text(c, strconv.Itoa(other)).FontSize(size).Mono().Shrink(0).
					Color(a.palette.StatusColor(theme, other))
				ui.Wrap(c, otherDescs[i]).FontSize(size).Muted().Grow(1).MinWidth(0)
			})
		}
	})
}

func (a *App) responseSizeHover(c ui.C, response *model.Response, value string) {
	labels, theme, canvas := &a.S.Response, c.Theme(), c.Canvas()
	size := theme.Metrics.FontSizeS
	var headerBytes, gzipBytes int64
	requestHeaders, requestBody := "—", "—"
	if stats := response.HTTPSize; stats != nil {
		headerBytes, gzipBytes = stats.ResponseHeaders, stats.GzipBody
		requestHeaders = format.ByteSize(stats.RequestHeaders)
		requestBody = format.ByteSize(stats.RequestBody)
	} else {
		for _, header := range response.Headers {
			headerBytes += int64(len(header.Key) + len(header.Value) + len(": \r\n"))
		}
	}
	type sizeRow struct{ label, value string }
	responseRows := []sizeRow{{labels.HeaderSizeEstimate, format.ByteSize(headerBytes)}}
	if gzipBytes > 0 {
		responseRows = append(responseRows, sizeRow{labels.GzipBodySize, format.ByteSize(gzipBytes)}, sizeRow{labels.DecodedBodySize, value})
	} else {
		responseRows = append(responseRows, sizeRow{labels.BodySize, value})
	}
	if response.Truncated {
		responseRows = append(responseRows, sizeRow{labels.KeptBody, format.ByteSize(int64(len(response.Body)))})
	}
	requestRows := []sizeRow{{labels.RequestHeaderSize, requestHeaders}, {labels.RequestBodySize, requestBody}}
	var compressionRows []sizeRow
	compressionColor, compressionBackground := theme.Success, theme.Success.WithAlpha(0.10)
	if gzipBytes > 0 && response.Size > 0 {
		difference := response.Size - gzipBytes
		rate := float64(difference) / float64(response.Size) * 100
		label := labels.GzipSaved
		if difference < 0 {
			label, difference = labels.GzipAdded, -difference
			compressionColor, compressionBackground = theme.PopoverForeground, theme.Muted
		}
		compressionRows = []sizeRow{{labels.GzipRate, fmt.Sprintf("%.1f%%", rate)}, {label, format.ByteSize(difference)}}
	}
	width := max(
		canvas.TextWidthWeight(labels.Size, size, gfx.WeightBold),
		canvas.TextWidthWeight(labels.Title, size, gfx.WeightBold),
		canvas.TextWidthWeight(labels.Netlog.Request, size, gfx.WeightBold),
	)
	for _, rows := range [][]sizeRow{responseRows, requestRows} {
		for _, row := range rows {
			width = max(width, canvas.TextWidth(row.label, size)+Space3+
				canvas.TextWidthStyle(row.value, gfx.TextStyle{Size: size, Mono: true}))
		}
	}
	for _, row := range compressionRows {
		width = max(width, 2*Space2+canvas.TextWidth(row.label, size)+Space3+
			canvas.TextWidthStyle(row.value, gfx.TextStyle{Size: size, Mono: true, Weight: gfx.WeightBold}))
	}
	a.responseMetricHover(c, "size", labels.Size, value, icons.HardDrive, width+2*Space2+Space1, func() {
		ui.Text(c, labels.Title).FontSize(size).Bold().Color(theme.Primary)
		for i, row := range responseRows {
			a.responseMetricRow(c.KeyInt(i), row.label, row.value)
		}
		if len(compressionRows) > 0 {
			ui.Column(c).FillWidth().Pad(Space2).Gap(Space1).Radius(theme.Metrics.RadiusControl).
				Background(compressionBackground).Children(func() {
				for i, row := range compressionRows {
					ui.Row(c.KeyInt(i)).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
						ui.Text(c, row.label).Grow(1).FontSize(size).Color(compressionColor)
						ui.Text(c, row.value).Mono().Bold().Shrink(0).FontSize(size).Color(compressionColor)
					})
				}
			})
		}
		ui.Divider(c)
		ui.Text(c, labels.Netlog.Request).FontSize(size).Bold().Color(theme.Primary)
		for i, row := range requestRows {
			a.responseMetricRow(c.KeyInt(len(responseRows)+i), row.label, row.value)
		}
	})
}

func (a *App) responseNetworkHover(c ui.C, response *model.Response) {
	theme, canvas := c.Theme(), c.Canvas()
	size := theme.Metrics.FontSizeS
	label := a.S.Response.ConnOverview
	facts := a.responseConnFacts(response)
	var labelWidth, valueWidth float32
	for _, fact := range facts {
		labelWidth = max(labelWidth, canvas.TextWidth(fact.label, size))
		valueWidth = max(valueWidth, canvas.TextWidth(fact.value, size))
	}
	labelWidth += Space1 / 2
	width := max(canvas.TextWidthWeight(label, size, gfx.WeightBold), labelWidth+Space2+min(valueWidth, size*14))
	a.responseMetricHover(c, "network", label, "", icons.Globe, width+2*Space2+Space1, func() {
		for i, fact := range facts {
			if i == 3 || i == 5 {
				ui.Divider(c)
			}
			ui.Row(c.KeyInt(i)).FillWidth().Gap(Space2).Items(ui.Start).Children(func() {
				ui.Text(c, fact.label).Width(labelWidth).Shrink(0).FontSize(size).Muted()
				ui.Wrap(c, fact.value).Grow(1).MinWidth(0).FontSize(size).Color(theme.PopoverForeground)
			})
		}
	})
}

const (
	responseDurationBarWidth  = Space6 * 4
	responseDurationBarHeight = Space3
)

func (a *App) responseDurationHover(c ui.C, response *model.Response, value string) {
	labels, theme, canvas := a.S.Response, c.Theme(), c.Canvas()
	size := theme.Metrics.FontSizeS
	phases := response.Timeline
	width := canvas.TextWidthWeight(labels.Duration, size, gfx.WeightBold)
	if len(phases) == 0 {
		width = max(width, canvas.TextWidth(labels.NoTimeline, size))
	}
	var nameWidth, valueWidth float32
	for _, phase := range phases {
		nameWidth = max(nameWidth, canvas.TextWidth(a.responsePhaseLabel(phase.Kind), size))
		valueWidth = max(valueWidth, canvas.TextWidthStyle(formatNetDuration(phase.Duration), gfx.TextStyle{Size: size, Mono: true}))
	}
	if len(phases) > 0 {
		nameWidth += Space1 / 2
		valueWidth += Space1 / 2
		width = max(width, nameWidth+Space2+responseDurationBarWidth+Space2+valueWidth)
	}
	span := timelineSpan(phases, response.Duration)
	offsets, shares := phaseGeometry(phases, span)
	a.responseMetricHover(c, "duration", labels.Duration, value, icons.Clock, width+2*Space2+Space1, func() {
		if len(phases) == 0 {
			ui.Wrap(c, labels.NoTimeline).FontSize(size).Muted()
			return
		}
		radius := min(theme.Metrics.RadiusControl, responseDurationBarHeight/2)
		for i, phase := range phases {
			label := a.responsePhaseLabel(phase.Kind)
			duration := formatNetDuration(phase.Duration)
			color := a.phaseColor(phase.Kind)
			offset, share, phaseDuration := offsets[i], shares[i], phase.Duration
			ui.Row(c.KeyInt(i)).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				ui.Text(c, label).Width(nameWidth).Shrink(0).FontSize(size).Muted()
				ui.Slot(c).Grow(1).MinWidth(responseDurationBarWidth).Height(responseDurationBarHeight).
					Background(theme.Muted).Radius(radius).
					Draw(func(d *ui.DrawContext) {
						drawPhaseBar(d, offset, share, phaseDuration, color)
					})
				ui.Text(c, duration).Width(valueWidth).Shrink(0).TextEnd().Mono().FontSize(size).Color(theme.PopoverForeground)
			})
		}
	})
}

type responseMetricHoverState struct {
	anchor  gfx.Rect
	since   time.Duration
	hovered bool
}

func (a *App) responseMetricHover(c ui.C, key, label, value string, icon gfx.Icon, width float32, details func()) {
	theme := c.Theme()
	anchor := ui.Row(c).Shrink(0).Gap(Space1).Items(ui.Center).Children(func() {
		ui.Icon(c, icon).Size(compactIconSize, compactIconSize).Color(theme.MutedForeground)
		if value != "" {
			ui.Text(c, value).FontSize(theme.Metrics.FontSizeS).Muted()
		}
	})
	a.responseHoverCard(c, anchor, key, label, width, details)
}

func (a *App) responseHoverCard(c ui.C, anchor ui.Box, key, label string, width float32, details func()) {
	theme, canvas := c.Theme(), c.Canvas()
	id := ui.ID(c.Key(key))
	state := ui.State[responseMetricHoverState](c, key)
	anchor.HitWith(id, label, gfx.HitOptions{SkipFocus: true}).Draw(func(d *ui.DrawContext) { state.anchor = d.Rect })
	if !c.GetPage().GetPointerIn() || canvas.Hovered() != id {
		state.hovered = false
		return
	}
	now := canvas.Now()
	if !state.hovered {
		state.hovered, state.since = true, now
	}
	if wait := 180*time.Millisecond - (now - state.since); wait > 0 {
		canvas.RequestFrameIn(wait)
		return
	}
	c.GetF().Popup().Above(state.anchor, Space1, ui.End).Within(c.Bounds().Inset(gfx.All(Space2))).
		Width(width).Pad(Space2).Gap(Space1).Background(theme.Popover).
		Border(1, theme.Border).Radius(theme.Metrics.RadiusSurface).Children(func() {
		ui.Text(c, label).FontSize(theme.Metrics.FontSizeS).Bold().Color(theme.PopoverForeground)
		ui.Divider(c)
		details()
	})
}

func (a *App) responseMetricRow(c ui.C, label, value string) {
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		ui.Text(c, label).Grow(1).MinWidth(0).FontSize(c.Theme().Metrics.FontSizeS).Ellipsis().Muted()
		ui.Text(c, value).Mono().Shrink(0).FontSize(c.Theme().Metrics.FontSizeS).Color(c.Theme().PopoverForeground)
	})
}

func (a *App) responseSectionTabLabel(section responseSection) string {
	labels := &a.S.Response
	switch section {
	case responseEvents:
		return labels.SSEEvents
	case responseHeaders:
		return labels.Headers
	case responseCookies:
		return labels.Cookies
	case responseNetlog:
		return labels.Netlog.Title
	case responseTimeline:
		return labels.Timeline
	case responseLifecycle:
		return labels.Events
	case responseExample:
		return labels.Example
	case responseTests:
		return labels.Tests
	}
	return labels.Body
}

func (a *App) responseTabs(c ui.C, v *responseView, sections []responseSection, ready bool) {
	theme, canvas := c.Theme(), c.Canvas()
	// Reserve the metrics area even while sending, so status changes do not
	// move the active tab. Keep complete captions and expose the rest in a menu.
	available := a.editorWidth(c) - responseMetricsWidth - Space2
	var widths [responseExample + 1]float32
	var captions [responseExample + 1]string
	total := float32(0)
	for _, section := range sections {
		label := a.responseSectionTabLabel(section)
		streaming := len(sections) > 0 && sections[0] == responseEvents
		if streaming && section == responseTests {
			label = a.S.Response.SSETests
		}
		captions[section] = label
		tabWidth := canvas.TextWidthWeight(label, theme.Metrics.FontSizeM, gfx.WeightBold) + 2*Space1
		if section == responseHeaders || section == responseTests || section == responseCookies {
			tabWidth += 2*Space1 + canvas.TextWidth("00", theme.Metrics.FontSizeS)
		}
		widths[section] = tabWidth
		total += tabWidth + Space1/2
	}
	overflow := total > available
	if !overflow {
		v.tabsOpen = false
	}
	var overflowItems [responseExample + 1]responseSection
	hidden := overflowItems[:0]
	if overflow {
		available -= Space6 + Space2 + widths[v.section] + Space1/2
		for _, section := range sections {
			if section == v.section {
				continue
			}
			cost := widths[section] + Space1/2
			if cost > available || len(hidden) > 0 {
				hidden = append(hidden, section)
			} else {
				available -= cost
			}
		}
	}
	ui.Row(c).Grow(1).MinWidth(0).FillHeight().Items(ui.Center).Gap(Space1 / 2).FocusGroup(ui.FocusHorizontal).Children(func() {
		for _, section := range sections {
			if slices.Contains(hidden, section) {
				continue
			}
			label, tabWidth := captions[section], widths[section]
			accessibleLabel := label
			if section == responseTests && v.testsCount > 0 {
				accessibleLabel = v.testsLabel
			}
			count := 0
			if section == responseTests {
				count = v.testsCount
			} else if ready && (section == responseHeaders || section == responseCookies) {
				count = responseSectionCount(v, section)
			}
			fg := theme.MutedForeground
			if v.section == section {
				fg = theme.AccentForeground
			}
			tab := ui.TabBase(c.KeyInt(int(section)), &v.section, section, accessibleLabel).
				Width(tabWidth).Shrink(0).Height(TabBarHeight).Items(ui.Center).Justify(ui.Center).Gap(Space1)
			controlFeedback(tab, theme)

			tab.Radius(theme.Metrics.RadiusControl)
			tab.Children(func() {
				title := ui.Text(c, label).Color(fg)
				if v.section == section {
					title.Bold()
					ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Height(Space1 / 2).Background(theme.Primary)
				}
				if count > 0 {
					ui.Text(c, strconv.Itoa(count)).FontSize(theme.Metrics.FontSizeS).Color(fg).Background(theme.Muted).
						PadX(Space1 / 2).Radius(theme.Metrics.RadiusControl / 2).Shrink(0)
				}
			})
		}
		if len(hidden) > 0 {
			more := responseToolButton(c.Key("response-tabs-more"), a.S.Response.MoreTabs, icons.Ellipsis)
			if more.Clicked() {
				v.tabsOpen = !v.tabsOpen
			}
			ui.Menu(c, more, &v.tabsOpen, func(menu *ui.MenuItems) {
				for _, option := range hidden {
					if menu.Item(captions[option]).Clicked() {
						v.section = option
					}
				}
			})
		}
	})
}

func (a *App) responseCopy(c ui.C, body string) {
	a.copyWithFeedback(c, body, nil)
}
func (a *App) copyWithFeedback(c ui.C, body string, copied *bool) {
	c.After(func() {
		if err := app.SetClipboardText(body); err != nil {
			a.Toast(a.S.Response.CopyError, err.Error(), ui.ToastError)
			return
		}
		if copied != nil {
			*copied = true
			return
		}
		a.Toast(a.S.Response.Netlog.Copied, "", ui.ToastSuccess)
	})
}

func responseToolButton(c ui.C, label string, icon gfx.Icon) ui.Box {
	return ui.Button(c, label).Icon(icon).IconOnly().Ghost().Size(Space6+Space1, Space6+Space1).Shrink(0).Tooltip(label)
}

func (a *App) responseBodyView(c ui.C, t *Tab, v *responseView) {
	pane := ui.Column(c).FillWidth().Grow(1)
	v.sectionArrival.paint(c.Key("response-section-arrival"), pane, v.section)
	if pane.Shortcut(ui.Primary, "f") {
		v.find = true
	}
	if pane.Shortcut(ui.Primary, "a") && v.code.editor != nil {
		v.code.editor.SetSelection(text.Range{End: v.code.editor.RuneCount()})
	}
	if pane.Shortcut(ui.Primary, "c") && v.code.editor != nil {
		if selected := v.code.selectedText(); selected != "" {
			a.responseCopy(c, selected)
		}
	}
	pane.Children(func() { a.responseBodyContent(c, t, v) })
}

func (a *App) responseModeLabel(mode responseMode) string {
	switch mode {
	case responseJSON:
		return a.S.Response.BodyJSON
	case responseXML:
		return a.S.Response.BodyXML
	case responseHTML:
		return a.S.Response.BodyHTML
	case responseYAML:
		return a.S.Response.BodyYAML
	case responseJavaScript:
		return a.S.Response.BodyJavaScript
	case responseMarkdown:
		return a.S.Response.BodyMarkdown
	case responseHex:
		return a.S.Response.BodyHex
	case responseBase64:
		return a.S.Response.BodyBase64
	default:
		return a.S.Response.Raw
	}
}

func (a *App) responseImageModeLabel(mode responseImageMode) string {
	switch mode {
	case imageFill:
		return a.S.Response.ImageFill
	case imageStretch:
		return a.S.Response.ImageStretch
	case imageTile:
		return a.S.Response.ImageTile
	case imageOriginal:
		return a.S.Response.ImageOriginal
	default:
		return a.S.Response.ImageFit
	}
}

func (a *App) responseEncodingLabel(enc format.BodyEncoding) string {
	switch enc {
	case format.EncodingUTF8:
		return "UTF-8"
	case format.EncodingGBK:
		return "GBK"
	case format.EncodingGB18030:
		return "GB18030"
	case format.EncodingBig5:
		return "Big5"
	case format.EncodingISO88591:
		return "ISO-8859-1"
	case format.EncodingShiftJIS:
		return "Shift_JIS"
	case format.EncodingEUCKR:
		return "EUC-KR"
	case format.EncodingUTF16LE:
		return "UTF-16LE"
	case format.EncodingUTF16BE:
		return "UTF-16BE"
	default:
		return a.S.Response.EncodingAuto
	}
}

func (a *App) responseBodyContent(c ui.C, t *Tab, v *responseView) {
	theme := c.Theme()
	body, tokens, limited := v.pretty, v.prettyTokens, v.prettyLimited
	ui.Row(c).FillWidth().Height(TabBarHeight).Shrink(0).PadX(Space3).Gap(Space1).Items(ui.Center).
		Background(theme.Card).Children(func() {
		labels := &a.S.Response
		if ui.Select(c.Key("response-mode"), &v.mode, responseLanguages, a.responseModeLabel).
			Label(a.S.Response.ViewMode).Small().Width(Space6 * 6).Shrink(0).Changed() {
			v.showImage, v.showHTML = false, false
		}
		showingImage := v.showImage && len(v.previewImage.Pix) > 0
		if showingImage {
			ui.Select(c.Key("image-mode"), &v.imageMode, responseImageModes, a.responseImageModeLabel).
				Label(labels.ImageMode).Small().Width(Space6 * 5).Shrink(0)
		} else {
			if ui.Select(c.Key("response-encoding"), &v.encoding, responseEncodings, a.responseEncodingLabel).
				Label(labels.Encoding).Small().Width(Space6 * 5).Shrink(0).Changed() {
				v.prepare(t.Response, v.displayLimit, v.jsonIndent)
			}
		}
		body, tokens, limited = v.displayedBody()
		if v.displayMode != v.mode || v.displayCompact != v.jsonCompact {
			v.displayMode = v.mode
			v.displayCompact = v.jsonCompact
			v.code.structure = jsonCodeState{}
		}
		v.code.set(body, tokens)
		v.code.snapshot.CurrentLine = true
		v.code.json = v.mode == responseJSON && v.json && !v.jsonCompact
		v.code.copyText = func(text string) { a.responseCopy(c, text) }
		v.code.jsonCopyKey = labels.CopyJSONKey
		v.code.jsonCopyValue = labels.CopyJSONValue
		v.code.jsonCopyObject = labels.CopyJSONObject
		v.code.jsonCopyArray = labels.CopyJSONArray
		v.code.jsonCopyAll = labels.CopyJSONAll
		v.code.jsonFoldObject = labels.FoldJSONObject
		v.code.jsonUnfoldObject = labels.UnfoldJSONObject
		v.code.jsonFoldArray = labels.FoldJSONArray
		v.code.jsonUnfoldArray = labels.UnfoldJSONArray
		v.code.foldLabel, v.code.unfoldLabel = a.S.P3.EditorFoldLine, a.S.P3.EditorUnfoldLine
		if v.code.json {
			v.code.structure.update(body)
		}
		copied := successPulse(c.Key("response-copy"), &v.copied)
		if copied {
			ui.Text(c, labels.Netlog.Copied).FontSize(theme.Metrics.FontSizeS).Color(theme.Success).Grow(1).MinWidth(0).Ellipsis()
		} else if showingImage {
			dims := fmt.Sprintf("%d × %d", v.previewImage.Width, v.previewImage.Height)
			ui.Text(c.Key("image-dimensions"), dims).FontSize(theme.Metrics.FontSizeS).Color(theme.MutedForeground).
				PadX(Space1).Grow(1).MinWidth(0).Ellipsis()
		} else if !v.showImage && !v.showHTML {
			position := text.PositionAt(body, v.code.editor.ByteOffset(v.code.editor.Caret()))
			label := fmt.Sprintf(labels.CaretPosition, position.Line+1, position.Column+1)
			ui.Text(c.Key("caret-position"), label).HitWith(ui.ID(c.Part("caret-position")), label, gfx.HitOptions{Role: gfx.RoleStatus, SkipFocus: true}).
				FontSize(theme.Metrics.FontSizeS).Color(theme.MutedForeground).Grow(1).MinWidth(0).Ellipsis()
		} else {
			ui.Spacer(c)
		}
		if len(v.previewImage.Pix) > 0 {
			imageBg := theme.Card.WithAlpha(0)
			if v.showImage {
				imageBg = theme.Secondary
			}
			if responseToolButton(c.Key("view-image"), labels.ViewImage, icons.Image).Background(imageBg).Clicked() {
				v.showImage = !v.showImage
				if v.showImage {
					v.showHTML = false
				}
			}
		}
		if v.previewHTML {
			htmlBg := theme.Card.WithAlpha(0)
			if v.showHTML {
				htmlBg = theme.Secondary
			}
			if responseToolButton(c.Key("view-html"), labels.Preview, icons.Eye).Background(htmlBg).Clicked() {
				v.showHTML = !v.showHTML
				if v.showHTML {
					v.showImage = false
				}
			}
		}
		if !showingImage {
			if responseToolButton(c.Key("find"), labels.Search, icons.Search).Clicked() {
				v.find = !v.find
			}
			wrapBg := theme.Card.WithAlpha(0)
			if v.wrap {
				wrapBg = theme.Secondary
			}
			if responseToolButton(c.Key("wrap"), labels.Wrap, icons.WrapText).Background(wrapBg).Clicked() {
				v.wrap = !v.wrap
			}
		}
		if v.code.json {
			a.codeFoldButton(c.Key("fold"), &v.code.structure, func() { v.code.editor.MoveTo(0, false) })
		}
		if (v.json && v.mode == responseJSON) || v.completeJSON {
			ui.Row(c).Width(Space2).Shrink(0)
		}
		if v.json && v.mode == responseJSON && !v.jsonCompact {
			label := a.S.Response.SortKeys
			if v.sortLimited {
				// Viva skips disabled controls when hovering. Give their wrapper
				// a tooltip identity so the size-limit explanation remains visible.
				hint := a.S.Response.SortKeysLimit
				ui.Row(c.Key("sort-limit")).Shrink(0).Hit(ui.ID(c.Part("sort-limit-tip")), hint).Tooltip(hint).Children(func() {
					responseToolButton(c.Key("sort-keys"), label, icons.ArrowDownAZ).Tooltip(hint).Disabled(true)
				})
			} else {
				sortBg := theme.Card.WithAlpha(0)
				if v.sortKeys {
					sortBg = theme.Secondary
				}
				if responseToolButton(c.Key("sort-keys"), label, icons.ArrowDownAZ).Background(sortBg).Clicked() {
					v.sortKeys = !v.sortKeys
					v.code.structure = jsonCodeState{}
				}
			}
		}
		if v.completeJSON {
			if responseToolButton(c.Key("format-json"), labels.FormatJSON, icons.Braces).Clicked() {
				v.mode, v.jsonCompact = responseJSON, false
			}
		}
		more := responseToolButton(c.Key("more"), labels.More, icons.Ellipsis)
		if more.Clicked() {
			v.moreOpen = !v.moreOpen
		}
		if v.moreOpen {
			more.Tooltip("")
		}
		ui.Menu(c, more, &v.moreOpen, func(menu *ui.MenuItems) {
			pinLabel := labels.ExampleSave
			if responseMatchesExample(t) {
				pinLabel = labels.ExampleClear
			}
			if menu.Item(pinLabel).Icon(icons.BookOpen).Clicked() {
				a.toggleResponseExample(t)
			}
			if v.completeJSON && menu.Item(labels.CompactJSON).Icon(icons.Minimize2).Clicked() {
				v.mode, v.jsonCompact = responseJSON, true
			}
		})
		ui.Row(c).Width(Space2).Shrink(0)
		copyIcon := icons.Copy
		if copied {
			copyIcon = icons.Check
		}
		if responseToolButton(c.Key("copy"), labels.Copy, copyIcon).Clicked() {
			copyBody := string(t.Response.Body)
			if len(v.decodedBody) > 0 {
				copyBody = string(v.decodedBody)
			}
			a.copyWithFeedback(c, copyBody, &v.copied)
		}
		if responseToolButton(c.Key("download"), labels.Download, icons.Download).Clicked() {
			c.After(func() {
				if state := a.request.tabs[t.ID]; state != nil && t.job != nil {
					state.downloadJob, state.downloadPath = t.job, ""
				}
			})
		}
	})
	if v.showImage && len(v.previewImage.Pix) > 0 {
		a.responseImageView(c, v)
		return
	}
	if v.showHTML && v.previewHTML {
		ui.Scroll(c).FillWidth().Grow(1).Scrollbars().Pad(Space3).Children(func() {
			if v.previewText == "" {
				ui.Text(c, a.S.Response.EmptyPreview).Muted()
			} else {
				ui.Paragraph(c, v.previewText, 0).FillWidth()
			}
		})
		return
	}
	if v.preparing != nil && v.mode == responseJSON {
		ui.Text(c, a.S.Response.PreparingJSON).Pad(Space2).Muted()
	} else if limited {
		ui.Paragraph(c, a.S.Response.DisplayLimit, 0).Pad(Space2).Muted()
	}
	v.updateSearch(body)
	var marks []text.Span
	if v.find {
		marks = v.matches
	}
	v.code.flat = true
	ui.Column(c.Key("response-editor")).FillWidth().Grow(1).MinHeight(0).Children(func() {
		v.code.declare(c, a.S.Response.CodeBody, a.palette, v.wrap, marks)
		if v.find {
			a.responseFindBar(c.Key("find-overlay"), v)
		}
	})
}

type responseFindOptions struct {
	caseSensitive, wholeWord, regex bool
}

func (v *responseView) updateSearch(body string) {
	options := v.findOptions
	if v.searched == v.query && v.searchBody == body && v.searchedOptions == options {
		return
	}
	v.searched, v.searchBody, v.match = v.query, body, 0
	v.searchedOptions, v.invalidRegex = options, false
	v.matches = v.matches[:0]
	if v.query == "" {
		return
	}
	pattern := v.query
	if !options.regex {
		pattern = regexp.QuoteMeta(pattern)
	}
	if !options.caseSensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		v.invalidRegex = true
		return
	}
	for _, match := range re.FindAllStringIndex(body, -1) {
		start, end := match[0], match[1]
		if start == end {
			continue
		}
		if options.wholeWord {
			before, _ := utf8.DecodeLastRuneInString(body[:start])
			after, _ := utf8.DecodeRuneInString(body[end:])
			if isWordRune(before) || isWordRune(after) {
				continue
			}
		}
		v.matches = append(v.matches, text.Span{Start: start, End: end})
	}
	if len(v.matches) > 0 {
		v.code.selectMatch(v.matches[0])
	}
}

func (v *responseView) stepMatch(delta int) {
	if len(v.matches) == 0 {
		return
	}
	v.match = (v.match + delta + len(v.matches)) % len(v.matches)
	v.code.selectMatch(v.matches[v.match])
}

func (v *responseView) onFindKey(event gfx.KeyEvent) gfx.EventResult {
	command, ok := components.FindBarCommandForKey(event, true)
	if !ok {
		return gfx.EventResult{}
	}
	switch command {
	case components.FindBarNext:
		v.stepMatch(1)
	case components.FindBarPrevious:
		v.stepMatch(-1)
	case components.FindBarCloseCommand:
		v.find = false
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (a *App) responseFindBar(c ui.C, v *responseView) {
	theme, labels := c.Theme(), &a.S.Response
	ui.Row(c).Width(Space6*19).Absolute().Top(Space2).Right(Space2).
		Background(theme.Card).Border(1, theme.Border).Radius(theme.Metrics.RadiusSurface).
		Pad(Space1).Gap(Space1).Items(ui.Center).Children(func() {
		ui.TextField(c, &v.query, a.S.Response.SearchHint, a.S.Response.SearchHint).Icon(icons.Search).Grow(1).MinWidth(0).AutoFocus().OnKey(v.findKey)
		a.editorFindToggle(c, "Aa", a.S.P3.EditorCase, v.findOptions.caseSensitive, func() { v.findOptions.caseSensitive = !v.findOptions.caseSensitive })
		a.editorFindToggle(c, "ab", a.S.P3.EditorWord, v.findOptions.wholeWord, func() { v.findOptions.wholeWord = !v.findOptions.wholeWord })
		a.editorFindToggle(c, ".*", labels.SearchRegex, v.findOptions.regex, func() { v.findOptions.regex = !v.findOptions.regex })
		v.updateSearch(v.code.snapshot.Value)

		if ui.Button(c, a.S.Response.PreviousMatch).Icon(icons.ChevronUp).IconOnly().Ghost().Disabled(len(v.matches) == 0).Clicked() {
			v.stepMatch(-1)
		}
		if ui.Button(c, a.S.Response.NextMatch).Icon(icons.ChevronDown).IconOnly().Ghost().Disabled(len(v.matches) == 0).Clicked() {
			v.stepMatch(1)
		}
		if v.invalidRegex {
			ui.Text(c, labels.InvalidSearchRegex).FontSize(theme.Metrics.FontSizeS).Color(theme.Danger).Shrink(0)
		} else if len(v.matches) == 0 {
			ui.Text(c, labels.NoMatches).FontSize(theme.Metrics.FontSizeS).Muted().Shrink(0)
		} else {
			if v.countPattern != a.S.Response.MatchCount || v.countIndex != v.match || v.countTotal != len(v.matches) {
				v.countPattern, v.countIndex, v.countTotal = a.S.Response.MatchCount, v.match, len(v.matches)
				v.count = fmt.Sprintf(v.countPattern, v.match+1, len(v.matches))
			}
			ui.Text(c, v.count).FontSize(theme.Metrics.FontSizeS).Muted().Shrink(0)
		}
		if ui.Button(c, a.S.Response.CloseSearch).Icon(icons.X).IconOnly().Ghost().Clicked() {
			v.find = false
		}
	})
}

func responseMatchesExample(t *Tab) bool {
	if t == nil || t.Response == nil || t.Request.Example == nil {
		return false
	}
	ex := t.Request.Example
	return ex.StatusCode == t.Response.StatusCode && bytes.Equal(ex.Body, t.Response.Body)
}

func (a *App) toggleResponseExample(t *Tab) {
	if t == nil || t.Response == nil {
		return
	}
	if responseMatchesExample(t) {
		t.Request.Example = nil
		a.Toast(a.S.Response.ExampleRemoved, "", ui.ToastSuccess)
	} else {
		t.Request.Example = t.Response.Clone()
		a.Toast(a.S.Response.ExamplePinned, "", ui.ToastSuccess)
	}
	t.Dirty = true
	if t.CollectionID == "" {
		return
	}
	if _, ok := a.Svc.Collections.Get(t.CollectionID); !ok {
		return
	}
	saved, err := a.Svc.Collections.SaveRequest(t.CollectionID, "", t.Request.Clone())
	if err != nil {
		a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
		return
	}
	t.Request, t.Dirty = saved, false
}

func (a *App) responseExampleView(c ui.C, t *Tab, v *responseView) {
	ex := t.Request.Example
	if ex == nil {
		ui.Text(c, a.S.Response.ExampleEmpty).Muted()
		return
	}
	theme := c.Theme()
	status := ex.Status
	if status == "" && ex.StatusCode > 0 {
		status = strconv.Itoa(ex.StatusCode)
	}
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		if status != "" {
			ui.Text(c, status).Color(a.palette.StatusColor(theme, ex.StatusCode)).Shrink(0)
		}
		if ex.Size > 0 {
			ui.Text(c, format.ByteSize(ex.Size)).Muted().FontSize(theme.Metrics.FontSizeS)
		}
	})
	if contentType := exampleContentType(ex); strings.HasPrefix(strings.ToLower(contentType), "image/") {
		if img := responseImage(ex.Body); len(img.Pix) > 0 {
			a.paintImageViewport(c, img, imageFit, nil)
			return
		}
	}
	body := string(ex.Body)
	var tokens [][]format.Token
	if pretty, err := format.PrettyJSON(ex.Body, strings.Repeat(" ", a.Svc.Settings.Get().JSONIndentWidth())); err == nil {
		body = pretty
		tokens = format.TokenizeJSON(body)
	}
	v.exampleCode.flat = true
	v.exampleCode.json = tokens != nil
	v.exampleCode.copyText = func(text string) { a.responseCopy(c, text) }
	labels := &a.S.Response
	v.exampleCode.jsonCopyKey = labels.CopyJSONKey
	v.exampleCode.jsonCopyValue = labels.CopyJSONValue
	v.exampleCode.jsonCopyObject = labels.CopyJSONObject
	v.exampleCode.jsonCopyArray = labels.CopyJSONArray
	v.exampleCode.jsonCopyAll = labels.CopyJSONAll
	v.exampleCode.jsonFoldObject = labels.FoldJSONObject
	v.exampleCode.jsonUnfoldObject = labels.UnfoldJSONObject
	v.exampleCode.jsonFoldArray = labels.FoldJSONArray
	v.exampleCode.jsonUnfoldArray = labels.UnfoldJSONArray
	v.exampleCode.set(body, tokens)
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		v.exampleCode.declare(c, a.S.Response.Example, a.palette, true, nil)
	})
}

func exampleContentType(ex *model.Response) string {
	if ex == nil {
		return ""
	}
	for _, header := range ex.Headers {
		if strings.EqualFold(header.Key, "Content-Type") {
			return header.Value
		}
	}
	return ""
}

func responseImageRect(viewport gfx.Rect, imgW, imgH int, mode responseImageMode) gfx.Rect {
	if viewport.Width <= 0 || viewport.Height <= 0 || imgW <= 0 || imgH <= 0 {
		return gfx.Rect{}
	}
	w, h := float32(imgW), float32(imgH)
	switch mode {
	case imageFill:
		scale := max(viewport.Width/w, viewport.Height/h)
		dw, dh := w*scale, h*scale
		return gfx.Rect{
			X:      viewport.X + (viewport.Width-dw)/2,
			Y:      viewport.Y + (viewport.Height-dh)/2,
			Width:  dw,
			Height: dh,
		}
	case imageStretch:
		return viewport
	case imageOriginal:
		return gfx.Rect{X: viewport.X, Y: viewport.Y, Width: w, Height: h}
	default:
		pad := float32(0)
		if viewport.Width > Space6*2 && viewport.Height > Space6*2 {
			pad = Space3
		}
		availW, availH := viewport.Width-2*pad, viewport.Height-2*pad
		scale := min(availW/w, availH/h)
		dw, dh := w*scale, h*scale
		return gfx.Rect{
			X:      viewport.X + (viewport.Width-dw)/2,
			Y:      viewport.Y + (viewport.Height-dh)/2,
			Width:  dw,
			Height: dh,
		}
	}
}

func responseTileBitmap(img gfx.Bitmap) gfx.Bitmap {
	const minTileSide = 128
	const maxTilePixels = 4 * 1024 * 1024
	if img.Width <= 0 || img.Height <= 0 || len(img.Pix) < img.Height*img.Stride {
		return gfx.Bitmap{}
	}
	if img.Width >= minTileSide && img.Height >= minTileSide {
		return img
	}
	repX := max((minTileSide+img.Width-1)/img.Width, 1)
	repY := max((minTileSide+img.Height-1)/img.Height, 1)
	for int64(img.Width*repX)*int64(img.Height*repY) > maxTilePixels {
		if repX >= repY && repX > 1 {
			repX--
		} else if repY > 1 {
			repY--
		} else {
			return img
		}
	}
	if repX == 1 && repY == 1 {
		return img
	}
	tw, th := img.Width*repX, img.Height*repY
	stride := tw * 4
	pix := make([]byte, th*stride)
	rowBytes := img.Width * 4
	for y := 0; y < img.Height; y++ {
		src := img.Pix[y*img.Stride : y*img.Stride+rowBytes]
		dstRow := pix[y*stride:]
		for rx := 0; rx < repX; rx++ {
			copy(dstRow[rx*rowBytes:], src)
		}
	}
	tileBlock := img.Height * stride
	for ry := 1; ry < repY; ry++ {
		copy(pix[ry*tileBlock:(ry+1)*tileBlock], pix[:tileBlock])
	}
	return gfx.Bitmap{Pix: pix, Width: tw, Height: th, Stride: stride}
}

func (a *App) paintImageViewport(c ui.C, img gfx.Bitmap, mode responseImageMode, tileCache *gfx.Bitmap) {
	if img.Width <= 0 || img.Height <= 0 {
		return
	}
	if mode == imageTile && tileCache != nil && len(tileCache.Pix) == 0 {
		*tileCache = responseTileBitmap(img)
	}
	tile := img
	if mode == imageTile && tileCache != nil && len(tileCache.Pix) > 0 {
		tile = *tileCache
	}
	ui.Slot(c.Key("image-viewport")).FillWidth().Grow(1).MinHeight(0).Background(c.Theme().Muted).
		Draw(func(d *ui.DrawContext) {
			r := d.Rect
			if r.Width <= 0 || r.Height <= 0 {
				return
			}
			d.Canvas.Clip(r)
			defer d.Canvas.Unclip()
			if mode == imageTile {
				tw, th := float32(tile.Width), float32(tile.Height)
				if tw <= 0 || th <= 0 {
					return
				}
				for y := r.Y; y < r.Y+r.Height; y += th {
					for x := r.X; x < r.X+r.Width; x += tw {
						d.Canvas.DrawBitmap(tile, gfx.Rect{X: x, Y: y, Width: tw, Height: th})
					}
				}
				return
			}
			dst := responseImageRect(r, img.Width, img.Height, mode)
			if dst.Width > 0 && dst.Height > 0 {
				d.Canvas.DrawBitmap(img, dst)
			}
		})
}

func (a *App) responseImageView(c ui.C, v *responseView) {
	img := v.previewImage
	if img.Width <= 0 || img.Height <= 0 {
		return
	}
	if v.imageMode == imageOriginal {
		ui.Scroll(c.Key("image-scroll")).FillWidth().Grow(1).MinHeight(0).Sideways().Scrollbars().
			Background(c.Theme().Muted).Pad(Space3).Children(func() {
			ui.Image(c, img).Size(float32(img.Width), float32(img.Height)).Shrink(0)
		})
		return
	}
	a.paintImageViewport(c, img, v.imageMode, &v.previewTile)
}

func (a *App) responsePreviewView(c ui.C, v *responseView) {
	ui.Scroll(c).FillWidth().Grow(1).Scrollbars().Children(func() {
		switch {
		case v.previewHTML:
			if v.previewText == "" {
				ui.Text(c, a.S.Response.EmptyPreview).Muted()
			} else {
				ui.Paragraph(c, v.previewText, 0).FillWidth()
			}
		case len(v.previewImage.Pix) > 0:
			width := min(float32(v.previewImage.Width), c.Bounds().Width-Space6*2)
			ui.Image(c, v.previewImage).Size(width, width*float32(v.previewImage.Height)/float32(v.previewImage.Width))
		default:
			ui.Row(c).Gap(Space2).Items(ui.Center).Children(func() {
				ui.Icon(c, icons.Eye).Size(Space4, Space4).Color(c.Theme().MutedForeground)
				ui.Text(c, a.S.Response.PreviewUnavailable).Muted()
			})
		}
	})
}

func (a *App) responseHeaderTable(c ui.C, v *responseView) {
	if len(v.headerRows) == 0 {
		a.responseEmpty(c, icons.ListFilter, a.S.Response.NoHeaders)
		return
	}
	theme := c.Theme()
	table := ui.Table(c, &v.headerTable, ui.TableSpec{
		Rows:           ui.ID(c.Part("header-rows")).Scope(),
		Headers:        []string{a.S.Response.HeaderName, a.S.Response.HeaderValue},
		Columns:        []components.TableColumn{{Width: Space6 * 10}, {}},
		Source:         &v.headerRows,
		RowHeight:      theme.Metrics.ControlHeight,
		FontSize:       theme.Metrics.FontSizeS,
		CellPadding:    Space2,
		FitHeadings:    true,
		Scrollbar:      ui.ID(c.Part("header-scroll")),
		ScrollbarLabel: a.S.Response.Headers,
	}).Absolute().Top(0).Bottom(0).Left(0).Right(0).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Clip()
	if row, ok := table.RowClicked(); ok {
		v.headerTable.Select(row)
	}
	a.responseTableCopyMenu(c, table, &v.headerTable, v.headerRows)
}

func (a *App) responseCookieTable(c ui.C, v *responseView) {
	if len(v.source.Cookies) == 0 {
		a.responseEmpty(c, icons.Cookie, a.S.Response.NoCookies)
		return
	}
	v.cookieRows = make(ui.TableRows, len(v.source.Cookies))
	for i, cookie := range v.source.Cookies {
		expires := v.cookieExpires[i]
		if expires == "" {
			expires = a.S.Response.SessionCookie
		}
		v.cookieRows[i] = []string{cookie.Name, cookie.Value, cookie.Domain, cookie.Path, expires, a.responseBool(cookie.HTTPOnly), a.responseBool(cookie.Secure)}
	}
	theme := c.Theme()
	table := ui.Table(c, &v.cookieTable, ui.TableSpec{
		Rows: ui.ID(c.Part("cookie-rows")).Scope(),
		Headers: []string{a.S.Response.HeaderName, a.S.Response.HeaderValue, a.S.Response.CookieDomain,
			a.S.Response.CookiePath, a.S.Response.CookieExpires, a.S.Response.CookieHTTPOnly, a.S.Response.CookieSecure},
		Columns: []components.TableColumn{
			{Width: Space6 * 5}, {Width: Space6 * 7}, {Width: Space6 * 5}, {Width: Space6 * 4},
			{Width: Space6 * 9}, {Width: Space6 * 4}, {},
		},
		Source:      &v.cookieRows,
		RowHeight:   theme.Metrics.ControlHeight,
		FontSize:    theme.Metrics.FontSizeS,
		CellPadding: Space2,
		FitHeadings: true,
	}).FillWidth().Grow(1).MinHeight(0).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).Clip()
	if row, ok := table.RowClicked(); ok {
		v.cookieTable.Select(row)
	}
	a.responseTableCopyMenu(c, table, &v.cookieTable, v.cookieRows)
}

// responseTableCopyMenu copies the selected row's cells from a context menu.
func (a *App) responseTableCopyMenu(c ui.C, table ui.Box, state *ui.TableState, rows ui.TableRows) {
	table = table.Hit(ui.ID(c.Part("copy-menu")), a.S.Response.Netlog.CopyRow)
	ui.ContextMenu(c, table, func(menu *ui.MenuItems) {
		row := state.Selected()
		if row < 0 || row >= len(rows) {
			menu.Item(a.S.Response.Netlog.CopyRow).Disabled(true)
			return
		}
		cells := rows[row]
		if menu.Item(a.S.Response.Netlog.CopyName).Clicked() {
			a.responseCopy(c, cells[0])
		}
		if len(cells) > 1 && menu.Item(a.S.Response.Netlog.CopyValue).Clicked() {
			a.responseCopy(c, cells[1])
		}
		if menu.Item(a.S.Response.Netlog.CopyRow).Clicked() {
			a.responseCopy(c, strings.Join(cells, ": "))
		}
	})
}

func (a *App) responseBool(value bool) string {
	if value {
		return a.S.Response.Yes
	}
	return a.S.Response.No
}

func (a *App) responseEmpty(c ui.C, icon gfx.Icon, label string) {
	ui.Row(c).FillWidth().Gap(Space2).Pad(Space3).Items(ui.Center).Children(func() {
		ui.Icon(c, icon).Size(Space6, Space6).Color(c.Theme().MutedForeground)
		ui.Text(c, label).Muted()
	})
}

func (a *App) responseTimelineChart(c ui.C, v *responseView) {
	if len(v.source.Timeline) == 0 && len(v.source.Redirects) == 0 {
		a.responseEmpty(c, icons.Activity, a.S.Response.NoTimeline)
		return
	}
	ui.Scroll(c).FillWidth().Grow(1).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(Space3).Pad(Space2).Children(func() {
			a.responseConnPanel(c, v)
			if len(v.source.Redirects) != 0 {
				a.responseRedirects(c.Key("redirects"), v.source)
				if len(v.source.Timeline) == 0 {
					return
				}
				ui.Divider(c)
			}
			if len(v.source.Timeline) == 0 {
				return
			}
			if v.source.Conn.Reused {
				ui.Text(c, a.S.Response.Netlog.Reused).Muted().FontSize(c.Theme().Metrics.FontSizeS)
			}
			a.phaseWaterfall(c, standardTimeline(v.source.Timeline), timelineSpan(v.source.Timeline, v.source.Duration))
		})
	})
}

// responseLifecycleView lists the send's lifecycle events, the same renderer
// the history detail uses.
func (a *App) responseLifecycleView(c ui.C, t *Tab) {
	r := t.Response
	ui.Scroll(c).FillWidth().Grow(1).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Pad(Space2).Children(func() {
			a.lifecycleEvents(c, lifecycleInput{
				Start:      r.StartedAt,
				Method:     t.Request.Method,
				URL:        t.Request.URL,
				StatusCode: r.StatusCode,
				Status:     r.Status,
				Duration:   r.Duration,
				Error:      t.Err,
				Timeline:   r.Timeline,
			})
		})
	})
}

func (a *App) responseConnFacts(r *model.Response) [8]struct{ label, value string } {
	l, conn := &a.S.Response, r.Conn
	facts := [8]struct{ label, value string }{
		{l.ConnHTTP, r.Proto}, {l.ConnLocal, conn.LocalAddr}, {l.ConnRemote, conn.RemoteAddr},
		{l.ConnTLS, conn.TLSVersion}, {l.ConnCipher, conn.TLSCipher},
		{l.ConnCert, conn.CertCN}, {l.ConnIssuer, conn.CertIssuer}, {l.ConnExpiry, ""},
	}
	if !conn.CertNotAfter.IsZero() {
		facts[7].value = conn.CertNotAfter.Format("2006-01-02 15:04:05 MST")
	}
	for i := range facts {
		if facts[i].value == "" {
			facts[i].value = l.ConnNone
		}
	}
	return facts
}

func (a *App) responseConnPanel(c ui.C, v *responseView) {
	theme, facts := c.Theme(), a.responseConnFacts(v.source)
	ui.Column(c).FillWidth().Border(1, theme.Border).Radius(theme.Metrics.RadiusSurface).
		Background(theme.Card).Pad(Space3).Children(func() {
		ui.Row(c).FillWidth().Gap(Space6).Children(func() {
			for column, indices := range [2][4]int{{0, 1, 4, 6}, {3, 2, 5, 7}} {
				ui.Column(c.KeyInt(column)).Grow(1).MinWidth(0).Gap(Space2).Children(func() {
					for _, i := range indices {
						a.responseConnFact(c.KeyInt(i), facts[i].label, facts[i].value)
					}
				})
			}
		})
	})
}

func (a *App) responseConnFact(c ui.C, label, value string) {
	theme := c.Theme()
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		ui.Text(c, label).Width(Space6 * 4).Shrink(0).Bold().FontSize(theme.Metrics.FontSizeS)
		ui.Text(c, value).Grow(1).MinWidth(0).Mono().FontSize(theme.Metrics.FontSizeS).Ellipsis().
			Hit(ui.ID(c.Key("fact")), value).Tooltip(value)
	})
}

func (a *App) phaseColor(kind model.PhaseKind) ui.Color {
	switch kind {
	case model.PhaseDNS:
		return a.palette.CodeNumber
	case model.PhaseConnect:
		return a.palette.Get
	case model.PhaseTLS:
		return a.palette.CodeKey
	case model.PhaseSend:
		return a.palette.Post
	case model.PhaseWait:
		return a.palette.Warning
	case model.PhaseDownload:
		return a.palette.CodeString
	default:
		return a.palette.CodePunct
	}
}

func (a *App) responsePhaseLabel(kind model.PhaseKind) string {
	switch kind {
	case model.PhaseDNS:
		return a.S.Response.PhaseDNS
	case model.PhaseConnect:
		return a.S.Response.PhaseConnect
	case model.PhaseTLS:
		return a.S.Response.PhaseTLS
	case model.PhaseSend:
		return a.S.Response.PhaseSend
	case model.PhaseWait:
		return a.S.Response.PhaseWait
	case model.PhaseDownload:
		return a.S.Response.PhaseDownload
	default:
		return a.S.Response.PhaseOther
	}
}
