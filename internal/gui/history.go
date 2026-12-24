package gui

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// historyState owns the page's filters, day groups, selection and cached
// display strings.
type historyState struct {
	search, cachedSearch     string
	caseSensitive, wholeWord bool
	cachedCase, cachedWord   bool
	method, cachedMethod     int
	status, cachedStatus     int
	methodMenu, statusMenu   bool
	list                     ui.ListState
	split                    ui.SplitterState
	rows                     []historyRow
	keys                     map[string]int
	nextKey, count, matched  int
	newest                   string
	day                      time.Time
	strings                  i18n.History
	collapsed                map[string]bool
	collapseGen, cachedGen   int
	detailTab                historyDetailTab
	detailSource             int
	detailID                 string
	ready, confirmClear      bool
}

type historyRow struct {
	key                  int
	group                bool
	entry                model.HistoryEntry
	label, day           string
	count                int
	collapsed            bool
	status, at, duration string
}

func (s *historyState) rowKey(i int) int      { return s.rows[i].key }
func (s *historyState) rowLabel(i int) string { return s.rows[i].label }

type historyDetailTab uint8

const (
	historyDetailRequest historyDetailTab = iota
	historyDetailResponse
	historyDetailTimeline
	historyDetailEvents
)

var historyDetailTabs = []historyDetailTab{historyDetailRequest, historyDetailResponse, historyDetailTimeline, historyDetailEvents}

func (a *App) historyDetailTabLabel(tab historyDetailTab) string {
	switch tab {
	case historyDetailResponse:
		return a.S.History.TabResponse
	case historyDetailTimeline:
		return a.S.History.TabTimeline
	case historyDetailEvents:
		return a.S.History.TabEvents
	default:
		return a.S.History.TabRequest
	}
}

var historyMethods = [...]model.Method{"", model.MethodGet, model.MethodPost, model.MethodPut, model.MethodPatch, model.MethodDelete}

// historySentRequest returns the request as sent for entries captured with a
// snapshot, falling back to the stored draft for older or identical entries.
func historySentRequest(entry model.HistoryEntry) model.Request {
	if entry.SentRequest != nil {
		return *entry.SentRequest
	}
	return entry.Request
}

// historyDetailRequest follows the detail pane's draft/as-sent choice.
func (a *App) historyDetailRequest(entry model.HistoryEntry) model.Request {
	if entry.SentRequest != nil && a.history.detailSource == 1 {
		return *entry.SentRequest
	}
	return entry.Request
}

func (s *historyState) matches(entry model.HistoryEntry) bool {
	req := historySentRequest(entry)
	if !matchText(req.URL, s.search, s.caseSensitive, s.wholeWord) &&
		!matchText(string(req.Method), s.search, s.caseSensitive, s.wholeWord) {
		return false
	}
	if s.method > 0 && s.method < len(historyMethods) && req.Method != historyMethods[s.method] {
		return false
	}
	if s.method == len(historyMethods) {
		for _, method := range historyMethods[1:] {
			if req.Method == method {
				return false
			}
		}
	}
	failed := entry.Error != "" || entry.StatusCode == 0
	if s.status == 5 {
		return failed
	}
	return s.status == 0 || !failed && entry.StatusCode/100 == s.status+1
}

func (s *historyState) toggleGroup(day string) {
	if s.collapsed == nil {
		s.collapsed = make(map[string]bool)
	}
	s.collapsed[day] = !s.collapsed[day]
	s.collapseGen++
}

// historyURLParts splits a URL into a short title (path and query) and its
// host, falling back to the whole URL when it does not parse.
func historyURLParts(raw string) (title, host string) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		// Authored URLs may contain {{var}} placeholders, which url.Parse
		// rejects; split scheme/host/path by hand so they still render.
		scheme, rest, ok := strings.Cut(raw, "://")
		if !ok || scheme == "" || rest == "" {
			return raw, ""
		}
		host, path, _ := strings.Cut(rest, "/")
		if host == "" {
			return raw, ""
		}
		return "/" + path, host
	}
	title = u.Path
	if title == "" {
		title = "/"
	}
	if u.RawQuery != "" {
		title += "?" + u.RawQuery
	}
	return title, u.Host
}

func (s *historyState) rebuild(entries []model.HistoryEntry, text i18n.History, now time.Time) {
	newest := ""
	if len(entries) > 0 {
		newest = entries[0].ID
	}
	localDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	// Entries are immutable; Add changes the newest ID even at the history limit.
	// Cache filtering, grouping and summaries by this signature, filters and locale.
	if s.ready && s.count == len(entries) && s.newest == newest && s.cachedSearch == s.search &&
		s.cachedCase == s.caseSensitive && s.cachedWord == s.wholeWord &&
		s.cachedMethod == s.method && s.cachedStatus == s.status && s.cachedGen == s.collapseGen &&
		s.day.Equal(localDay) && s.strings == text {
		return
	}
	selectedID := ""
	if i := s.list.Selected(); i >= 0 && i < len(s.rows) && !s.rows[i].group {
		selectedID = s.rows[i].entry.ID
	}
	s.ready, s.count, s.newest = true, len(entries), newest
	s.cachedSearch, s.cachedCase, s.cachedWord = s.search, s.caseSensitive, s.wholeWord
	s.cachedMethod, s.cachedStatus, s.cachedGen, s.day, s.strings = s.method, s.status, s.collapseGen, localDay, text
	previousKeys := s.keys
	s.keys = make(map[string]int, len(entries)*2)
	key := func(id string) int {
		k, ok := previousKeys[id]
		if !ok {
			s.nextKey++
			k = s.nextKey
		}
		s.keys[id] = k
		return k
	}
	clear(s.rows)
	s.rows = s.rows[:0]
	var filtered []model.HistoryEntry
	counts := make(map[string]int)
	for _, entry := range entries {
		if !s.matches(entry) {
			continue
		}
		filtered = append(filtered, entry)
		counts[entry.At.In(now.Location()).Format(time.DateOnly)]++
	}
	s.matched = len(filtered)
	today, yesterday := now.Format(time.DateOnly), now.AddDate(0, 0, -1).Format(time.DateOnly)
	lastDay, selected := "", -1
	for _, entry := range filtered {
		at := entry.At.In(now.Location())
		day := at.Format(time.DateOnly)
		if day != lastDay {
			label := at.Format(text.DateFormat)
			switch day {
			case today:
				label = text.Today
			case yesterday:
				label = text.Yesterday
			}
			s.rows = append(s.rows, historyRow{key: key("day:" + day), group: true, label: label,
				day: day, count: counts[day], collapsed: s.collapsed[day]})
			lastDay = day
		}
		if s.collapsed[day] {
			continue
		}
		status := strconv.Itoa(entry.StatusCode)
		if entry.Error != "" || entry.StatusCode == 0 {
			status = text.Error
		}
		req := historySentRequest(entry)
		if entry.ID == selectedID {
			selected = len(s.rows)
		}
		s.rows = append(s.rows, historyRow{key: key("entry:" + entry.ID), entry: entry,
			label:  string(req.Method) + " " + req.URL,
			status: status, at: at.Format(text.TimeFormat), duration: formatNetDuration(entry.Duration)})
	}
	s.list.Key, s.list.Label = s.rowKey, s.rowLabel
	s.list.Select(selected)
	if selected < 0 {
		s.list.ScrollTo(0, ui.ListStart)
	}
}

func historyHeaderSummary(req model.Request, empty string) (string, int) {
	var headers strings.Builder
	count := 0
	for _, header := range req.Headers {
		if header.Disabled || header.Key == "" {
			continue
		}
		count++
		if headers.Len() > 0 {
			headers.WriteByte('\n')
		}
		headers.WriteString(header.Key)
		headers.WriteString(": ")
		headers.WriteString(header.Value)
	}
	if headers.Len() == 0 {
		return empty, count
	}
	return headers.String(), count
}

func historyParamCount(req model.Request) int {
	count := 0
	for _, p := range req.Params {
		if !p.Disabled && p.Key != "" {
			count++
		}
	}
	return count
}

func historyBodySummary(b model.Body, text i18n.History) string {
	switch b.Mode {
	case model.BodyJSON, model.BodyRaw:
		return fmt.Sprintf(text.BodyText, b.Mode, len(b.Text))
	case model.BodyBinary:
		return fmt.Sprintf(text.BodyFile, b.FilePath)
	case model.BodyFormData:
		n := 0
		for _, f := range b.Form {
			if !f.Disabled {
				n++
			}
		}
		return fmt.Sprintf(text.BodyFields, n)
	case model.BodyURLEncoded:
		n := 0
		for _, f := range b.URLEncoded {
			if !f.Disabled {
				n++
			}
		}
		return fmt.Sprintf(text.BodyFields, n)
	}
	return text.NoBody
}

// historyPane remains an alias for callers of the original pane.
func (a *App) historyPane(c ui.C) { a.historyPage(c) }

func (a *App) historyViewTabs(c ui.C) {
	theme := c.Theme()
	tabs := []struct {
		id    historyViewTab
		label string
	}{
		{historyTabList, a.S.P1.HistoryTabHistory},
		{historyTabNetLog, a.S.P1.HistoryTabNetLog},
		{historyTabStats, a.S.P1.HistoryTabStats},
	}
	ui.Row(c).FillWidth().Shrink(0).Height(TabBarHeight).Gap(Space1).Items(ui.Center).Children(func() {
		for i, tab := range tabs {
			button := ui.TabBase(c.KeyInt(i), &a.p1.historyTab, tab.id, tab.label).Height(TabBarHeight).PadX(Space3).
				Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).
				Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
			button.Children(func() {
				color := theme.MutedForeground
				if a.p1.historyTab == tab.id {
					color = theme.Primary
					ui.Row(c).Absolute().Left(0).Right(0).Bottom(0).Height(2).Background(theme.Primary)
				}
				ui.Text(c, tab.label).Color(color)
			})
		}
	})
}

func (a *App) historyPage(c ui.C) {
	s, text, theme := &a.history, a.S.History, c.Theme()
	entries := a.Svc.History.List()
	ui.Column(c).Fill().Pad(Space4).Gap(Space3).Children(func() {
		a.studioSidebarHeader(c, icons.History, text.Title, func() {
			if a.p1.historyTab != historyTabList {
				return
			}
			if ui.Button(c, text.Clear).Icon(icons.Trash2).IconOnly().Outline().Tooltip(text.Clear).
				Disabled(len(entries) == 0).Color(theme.Danger).Clicked() {
				s.confirmClear = true
			}
		})
		a.historyViewTabs(c)
		if a.p1.historyTab == historyTabNetLog {
			a.netlogView(c)
			return
		}
		if a.p1.historyTab == historyTabStats {
			a.statsView(c)
			return
		}
		// Bounds is window-wide; subtract the rail, divider and page padding.
		width := max(0, c.Bounds().Width-RailWidth-1-2*Space4)
		const listMin, detailMin = 18 * Space4, 24 * Space4
		wide := width >= listMin+Space2+detailMin
		detailWidth := width
		var content ui.Box
		if wide {
			if s.split.Pos == 0 {
				s.split.Pos = 20 * Space4
			}
			// Clamp before Splitter updates its limits to prevent a squeezed resize frame.
			s.split.Pos = max(listMin, min(s.split.Pos, width-Space2-detailMin))
			detailWidth = width - s.split.Pos - Space2
			content = ui.Row(c).FillWidth().Grow(1).MinHeight(0)
		} else {
			content = ui.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(Space3)
		}
		content.Children(func() {
			var list ui.Box
			if wide {
				list = ui.Column(c).Width(s.split.Pos).Shrink(0).FillHeight().Gap(Space2)
			} else {
				list = ui.Column(c).FillWidth().Height(18 * Space4).Gap(Space2)
			}
			// Fixed row widths outlive their viewport after a drag or window resize.
			s.list.RowWidth = 0
			list.Children(func() {
				ui.Row(c).FillWidth().Gap(Space1).Items(ui.Center).Children(func() {
					field := studioSearchField(c, &s.search, text.Search, text.SearchPlaceholder).
						Action(icons.X, text.ClearSearch).Grow(1)
					if field.ActionClicked() {
						s.search = ""
					}
					a.editorFindToggle(c, "Cc", text.CaseSensitive, s.caseSensitive, func() { s.caseSensitive = !s.caseSensitive })
					a.editorFindToggle(c, "W", text.WholeWord, s.wholeWord, func() { s.wholeWord = !s.wholeWord })
				})
				// Rebuild after the search field painted, so typing filters this frame.
				s.rebuild(entries, text, time.Now())
				a.historyFilters(c)
				a.historyList(c)
			})
			var detail ui.Box
			if wide {
				bar := ui.Splitter(c, &s.split).Mins(listMin, detailMin).Label(text.ResizePanes)
				// Box-scoped shortcuts keep keyboard resizing local to this file.
				for _, key := range []struct {
					name string
					code gfx.Key
				}{{"left", gfx.KeyLeft}, {"right", gfx.KeyRight}, {"home", gfx.KeyHome}, {"end", gfx.KeyEnd}} {
					if bar.Shortcut(0, key.name) {
						c.After(func() { s.split.Key(gfx.KeyEvent{Target: s.split.ID, Key: key.code}) })
					}
				}
				detail = ui.Column(c).Grow(1).MinWidth(0).FillHeight()
			} else {
				detail = ui.Column(c).FillWidth().Grow(1).MinHeight(0)
			}
			detail.Background(theme.Card).Border(1, theme.Border).Radius(theme.Metrics.RadiusSurface).
				Pad(Space4).Gap(Space3).Children(func() { a.historyDetail(c, detailWidth-2*Space4) })
		})
	})
	ui.Modal(c, &s.confirmClear, text.ConfirmTitle, func() { ui.Paragraph(c, text.ConfirmBody, 0) }, func() {
		if ui.Button(c, text.Cancel).Outline().Clicked() {
			s.confirmClear = false
		}
		if ui.Button(c, text.ConfirmClear).Destructive().Clicked() {
			c.After(func() {
				if err := a.Svc.History.Clear(); err != nil {
					a.Toast(text.Error, err.Error(), ui.ToastError)
					return
				}
				s.confirmClear = false
			})
		}
	})
}

// historyFilters replaces the chip rows with two compact menus and a count.
func (a *App) historyFilters(c ui.C) {
	s, text, theme := &a.history, a.S.History, c.Theme()
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		methodLabel := text.AllMethods
		if s.method > 0 && s.method < len(historyMethods) {
			methodLabel = string(historyMethods[s.method])
		} else if s.method == len(historyMethods) {
			methodLabel = text.Other
		}
		method := a.historyFilterTrigger(c, methodLabel, text.Method)
		if method.Clicked() {
			s.methodMenu = !s.methodMenu
		}
		ui.Menu(c, method, &s.methodMenu, func(menu *ui.MenuItems) {
			for i := range len(historyMethods) + 1 {
				label := text.AllMethods
				if i > 0 && i < len(historyMethods) {
					label = string(historyMethods[i])
				} else if i == len(historyMethods) {
					label = text.Other
				}
				if menu.Item(label).Chosen(s.method == i).Clicked() {
					c.After(func() { s.method = i })
				}
			}
		})
		statusLabels := [...]string{text.AllStatuses, text.Success, text.Redirect, text.ClientError, text.ServerError, text.Error}
		status := a.historyFilterTrigger(c, statusLabels[s.status], text.Status)
		if status.Clicked() {
			s.statusMenu = !s.statusMenu
		}
		ui.Menu(c, status, &s.statusMenu, func(menu *ui.MenuItems) {
			for i, label := range statusLabels {
				if menu.Item(label).Chosen(s.status == i).Clicked() {
					c.After(func() { s.status = i })
				}
			}
		})
		ui.Spacer(c)
		ui.Text(c, fmt.Sprintf(text.CountFormat, s.matched)).Muted().FontSize(theme.Metrics.FontSizeS)
	})
}

func (a *App) historyFilterTrigger(c ui.C, label, tip string) ui.Box {
	theme := c.Theme()
	return ui.ButtonBase(c, label).Height(theme.Metrics.ControlHeight).PadX(Space2).Gap(Space1).
		Radius(theme.Metrics.RadiusControl).Border(1, theme.Border).Background(theme.Card).Tooltip(tip).
		Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).Focus(ui.Look{}.Ring(Space1/2, theme.Ring)).Transition().Children(func() {
		ui.Text(c, label).FontSize(theme.Metrics.FontSizeS)
		ui.Icon(c, icons.ChevronDown).Size(Space4, Space4).Color(theme.MutedForeground)
	})
}

func (a *App) historyList(c ui.C) {
	s, text, theme := &a.history, a.S.History, c.Theme()
	if len(s.rows) == 0 {
		empty := text.Empty
		if s.count > 0 {
			empty = text.NoMatches
		}
		ui.Column(c).Fill().Center().Gap(Space3).Children(func() {
			ui.Icon(c, icons.History).Size(2*Space6, 2*Space6).Color(theme.MutedForeground)
			ui.Paragraph(c, empty, 0).Muted().FillWidth()
		})
		return
	}
	ui.List(c, &s.list, len(s.rows), a.historyRow).Label(text.Title).FillWidth().Grow(1)
	if i, ok := s.list.Submitted(); ok && i >= 0 && i < len(s.rows) {
		row := s.rows[i]
		if row.group {
			c.After(func() { s.toggleGroup(row.day) })
		} else {
			a.openHistory(row.entry, false)
		}
	}
}

func (a *App) historyRow(row ui.ListRow) {
	item, theme, text := a.history.rows[row.Index], row.C.Theme(), a.S.History
	if item.group {
		row.Element.Height(theme.Metrics.ControlHeight + Space2).Background(a.palette.TableHeader).Children(func() {
			button := ui.ButtonBase(row.C, item.label).FillWidth().FillHeight().Ghost().Justify(ui.Start).
				PadX(Space2).Gap(Space2).Items(ui.Center).Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).
				Focus(ui.Look{}.Ring(2, theme.Ring)).Transition().Children(func() {
				caret := icons.ChevronDown
				if item.collapsed {
					caret = icons.ChevronRight
				}
				ui.Icon(row.C, caret).Size(Space4, Space4).Color(theme.MutedForeground)
				ui.Text(row.C, item.label).Bold().FontSize(theme.Metrics.FontSizeS).Grow(1).Ellipsis()
				ui.Text(row.C, strconv.Itoa(item.count)).Muted().FontSize(theme.Metrics.FontSizeS)
			})
			if button.Clicked() {
				row.C.After(func() { a.history.toggleGroup(item.day) })
			}
		})
		return
	}
	entry := item.entry
	sentReq := historySentRequest(entry)
	box := row.Element.Height(theme.Metrics.ControlHeight + Space2).PadX(Space2).PadY(Space1).Gap(Space2).
		Hover(ui.Look{}.Background(theme.Hover)).Pressed(ui.Look{}.Background(theme.Secondary)).Focus(ui.Look{}.Ring(1, theme.Ring)).Transition()
	if row.Selected() {
		box.Background(theme.Accent)
	}
	box.Children(func() {
		ui.Row(row.C).Grow(1).MinWidth(0).Gap(Space2).Items(ui.Center).Children(func() {
			a.MethodBadge(row.C, sentReq.Method)
			ui.Text(row.C, sentReq.URL).Bold().Grow(1).MinWidth(0).Ellipsis()
			code := entry.StatusCode
			if entry.Error != "" {
				code = 0
			}
			ui.Text(row.C, item.status).Color(a.palette.StatusColor(theme, code)).FontSize(theme.Metrics.FontSizeS).Shrink(0)
			ui.Text(row.C, item.at).Muted().FontSize(theme.Metrics.FontSizeS).Shrink(0)
		})
	})
	ui.ContextMenu(row.C, box, func(menu *ui.MenuItems) {
		if menu.Item(text.CopyURL).Icon(icons.Copy).Clicked() {
			row.C.After(func() { a.copyHistoryURL(sentReq.URL) })
		}
		if menu.Item(text.Delete).Icon(icons.Trash2).Destructive().Clicked() {
			row.C.After(func() { a.deleteHistory(entry.ID) })
		}
	})
}

func (a *App) historyDetail(c ui.C, width float32) {
	s, text, theme := &a.history, a.S.History, c.Theme()
	i := s.list.Selected()
	if i < 0 || i >= len(s.rows) || s.rows[i].group {
		ui.Column(c).Fill().Items(ui.Center).Justify(ui.Center).Gap(Space3).Children(func() {
			ui.Icon(c, icons.History).Size(Space6*2, Space6*2).Color(theme.MutedForeground)
			ui.Wrap(c, text.SelectEntry).Width(Space6 * 14).Muted()
		})
		return
	}
	item := s.rows[i]
	if s.detailID != item.entry.ID {
		s.detailID, s.detailSource = item.entry.ID, 0
	}
	req := a.historyDetailRequest(item.entry)
	_, host := historyURLParts(req.URL)
	_, headerCount := historyHeaderSummary(req, text.NoHeaders)
	body := historyBodySummary(req.Body, text)
	ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(Space3).Children(func() {
			ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
				a.MethodBadge(c, req.Method)
				ui.Text(c, req.URL).Weight(themes.WeightSemibold).FontSize(theme.Metrics.FontSizeL).Grow(1).MinWidth(0).Ellipsis().
					Hit(ui.ID(c.Key("url")), req.URL).Tooltip(req.URL)
			})
			stats := []struct{ label, value string }{
				{text.Target, host},
				{text.BodyStat, body},
				{text.ParamsStat, fmt.Sprintf(text.ParamsFormat, historyParamCount(req), headerCount)},
				{text.Result, item.status + " · " + item.duration},
			}
			columns := 4
			if width < 42*Space4 {
				columns = 2
			}
			ui.Column(c).FillWidth().Gap(Space2).Children(func() {
				for start := 0; start < len(stats); start += columns {
					ui.Row(c.KeyInt(start)).FillWidth().Gap(Space2).Children(func() {
						for _, stat := range stats[start : start+columns] {
							a.historyStat(c.Key(stat.label), stat.label, stat.value)
						}
					})
				}
			})
			if item.entry.Error != "" {
				ui.Paragraph(c, item.entry.Error, 0).FillWidth().Color(theme.Danger)
			}
			if item.entry.CredentialsOmitted {
				ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
					ui.Icon(c, icons.LockKeyhole).Size(Space4, Space4).Color(a.palette.Warning)
					ui.Wrap(c, text.CredentialsOmitted).Color(a.palette.Warning).Grow(1).MinWidth(0)
				})
			}
			var navigation ui.Box
			if width < 42*Space4 {
				navigation = ui.Column(c).FillWidth().Gap(Space2)
			} else {
				navigation = ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center)
			}
			navigation.Children(func() {
				ui.Text(c, item.entry.At.Local().Format(text.DateFormat+" "+text.TimeFormat)).Muted().FontSize(theme.Metrics.FontSizeS).Shrink(0)
				if width >= 42*Space4 {
					ui.Spacer(c)
				}
				ui.Choice(c, &s.detailTab, historyDetailTabs, a.historyDetailTabLabel).Shrink(0)
			})
			ui.Divider(c)
			switch s.detailTab {
			case historyDetailResponse:
				a.historyResponseTab(c, item)
			case historyDetailTimeline:
				a.historyTimelineTab(c, item)
			case historyDetailEvents:
				a.historyEventsTab(c, item)
			default:
				a.historyRequestTab(c, item)
			}
		})
	})
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		ui.Spacer(c)
		if ui.Button(c, text.Resend).Icon(icons.Send).Disabled(item.entry.CredentialsOmitted).Tooltip(text.Resend).Clicked() {
			c.After(func() { a.openHistory(item.entry, true) })
		}
		if ui.Button(c, text.CopyURL).Icon(icons.Copy).IconOnly().Ghost().Tooltip(text.CopyURL).Clicked() {
			c.After(func() { a.copyHistoryURL(a.historyDetailRequest(item.entry).URL) })
		}
		if ui.Button(c, text.Delete).Icon(icons.Trash2).IconOnly().Ghost().Tooltip(text.Delete).Color(theme.Danger).Clicked() {
			c.After(func() { a.deleteHistory(item.entry.ID) })
		}
	})
}

func (a *App) historyStat(c ui.C, label, value string) {
	theme := c.Theme()
	if value == "" {
		value = "—"
	}
	ui.Column(c).Basis(0).Grow(1).MinWidth(0).Gap(Space1).Pad(Space2).
		Background(a.palette.TableHeader).Radius(theme.Metrics.RadiusControl).Children(func() {
		ui.Text(c, label).Muted().FontSize(theme.Metrics.FontSizeS).Ellipsis()
		ui.Text(c, value).Bold().FontSize(theme.Metrics.FontSizeS).Ellipsis().
			Hit(ui.ID(c.Key(label)), value).Tooltip(value)
	})
}

func maskHistoryHeader(key, value string) string {
	name := strings.ToLower(strings.TrimSpace(key))
	switch {
	case name == "authorization", name == "cookie", name == "set-cookie", name == "proxy-authorization":
		return "••••••••"
	case strings.Contains(name, "token"), strings.Contains(name, "secret"), strings.Contains(name, "api-key"), strings.Contains(name, "apikey"):
		return "••••••••"
	default:
		return value
	}
}

// historyHeaderLines paints sent or received headers with blue keys, one line
// per header.
func (a *App) historyHeaderLines(c ui.C, joined string) {
	theme := c.Theme()
	ui.Column(c).FillWidth().Gap(Space1).Children(func() {
		for line := range strings.SplitSeq(joined, "\n") {
			key, value, _ := strings.Cut(line, ": ")
			ui.Row(c.Key(key+"\x00"+value)).FillWidth().Gap(Space2).
				Hit(ui.ID(c.Key(line)), line).Tooltip(line).Children(func() {
				ui.Text(c, key).Mono().FontSize(theme.Metrics.FontSizeS).Color(theme.Primary).Shrink(0)
				ui.Text(c, value).Mono().FontSize(theme.Metrics.FontSizeS).Grow(1).MinWidth(0).Ellipsis()
			})
		}
	})
}

func (a *App) historyRequestTab(c ui.C, item historyRow) {
	text, theme := a.S.History, c.Theme()
	if item.entry.SentRequest != nil {
		source := &a.history.detailSource
		if *source > 1 {
			*source = 0
		}
		ui.Column(c).FillWidth().Gap(Space2).Children(func() {
			ui.Choice(c, source, []int{0, 1}, func(v int) string {
				if v == 1 {
					return text.SourceSent
				}
				return text.SourceDraft
			}).Label(text.TabRequest).Shrink(0)
			ui.Paragraph(c, text.SourceSentHelp, 0).Muted().FontSize(theme.Metrics.FontSizeS).FillWidth()
		})
	}
	req := a.historyDetailRequest(item.entry)
	ui.Text(c, string(req.Method)+" "+req.URL).Mono().FontSize(theme.Metrics.FontSizeS).
		Hit(ui.ID(c.Key("request-url")), req.URL).Tooltip(req.URL)
	ui.Text(c, text.Headers).Bold().FontSize(theme.Metrics.FontSizeS)
	joined := strings.Builder{}
	for _, header := range req.Headers {
		if header.Disabled || header.Key == "" {
			continue
		}
		if joined.Len() > 0 {
			joined.WriteByte('\n')
		}
		joined.WriteString(header.Key)
		joined.WriteString(": ")
		joined.WriteString(maskHistoryHeader(header.Key, header.Value))
	}
	if joined.Len() == 0 {
		ui.Text(c, text.NoHeaders).Muted().FontSize(theme.Metrics.FontSizeS)
	} else {
		a.historyHeaderLines(c, joined.String())
	}
	ui.Text(c, text.Body).Bold().FontSize(theme.Metrics.FontSizeS)
	if req.Body.Mode == "" || req.Body.Mode == model.BodyNone {
		ui.Text(c, text.NoBody).Muted().FontSize(theme.Metrics.FontSizeS)
		return
	}
	a.historyBodyContent(c, req.Body)
}

// historyBodyContent paints the complete authored body: raw text in full, and
// form / urlencoded fields as blue-key lines, so nothing is truncated.
func (a *App) historyBodyContent(c ui.C, b model.Body) {
	theme := c.Theme()
	switch b.Mode {
	case model.BodyJSON, model.BodyRaw:
		if b.Text != "" {
			ui.Paragraph(c, b.Text, 0).FillWidth().Mono().FontSize(theme.Metrics.FontSizeS)
		}
	case model.BodyFormData:
		joined := strings.Builder{}
		for _, f := range b.Form {
			if f.Disabled || f.Key == "" {
				continue
			}
			if joined.Len() > 0 {
				joined.WriteByte('\n')
			}
			joined.WriteString(f.Key)
			joined.WriteString(": ")
			joined.WriteString(f.Value)
		}
		if joined.Len() > 0 {
			a.historyHeaderLines(c, joined.String())
		}
	case model.BodyURLEncoded:
		joined := strings.Builder{}
		for _, f := range b.URLEncoded {
			if f.Disabled || f.Key == "" {
				continue
			}
			if joined.Len() > 0 {
				joined.WriteByte('\n')
			}
			joined.WriteString(f.Key)
			joined.WriteString(": ")
			joined.WriteString(f.Value)
		}
		if joined.Len() > 0 {
			a.historyHeaderLines(c, joined.String())
		}
	}
}

func (a *App) historyResponseTab(c ui.C, item historyRow) {
	text, theme := a.S.History, c.Theme()
	snap := item.entry.Response
	code := item.entry.StatusCode
	if item.entry.Error != "" {
		code = 0
	}
	status := item.status
	proto := ""
	if snap != nil {
		if snap.Status != "" {
			status = snap.Status
		}
		proto = snap.Proto
	}
	ui.Row(c).FillWidth().Gap(Space2).Items(ui.Center).Children(func() {
		ui.Text(c, status).Bold().Color(a.palette.StatusColor(theme, code))
		if proto != "" {
			ui.Text(c, proto).Muted().FontSize(theme.Metrics.FontSizeS)
		}
		ui.Spacer(c)
		ui.Text(c, item.duration).Mono().FontSize(theme.Metrics.FontSizeS)
	})
	if snap == nil {
		ui.Paragraph(c, text.NoSnapshot, 0).Muted().FillWidth()
		return
	}
	if len(snap.Redirects) > 0 {
		a.responseRedirects(c, &model.Response{Redirects: snap.Redirects})
	}
	ui.Text(c, text.ResponseHeaders).Bold().FontSize(theme.Metrics.FontSizeS)
	if len(snap.Headers) == 0 {
		ui.Text(c, text.NoHeaders).Muted().FontSize(theme.Metrics.FontSizeS)
	} else {
		joined := strings.Builder{}
		for _, header := range snap.Headers {
			if joined.Len() > 0 {
				joined.WriteByte('\n')
			}
			joined.WriteString(header.Key)
			joined.WriteString(": ")
			joined.WriteString(maskHistoryHeader(header.Key, header.Value))
		}
		a.historyHeaderLines(c, joined.String())
	}
	ui.Text(c, text.ResponseBody).Bold().FontSize(theme.Metrics.FontSizeS)
	ui.Text(c, fmt.Sprintf(text.BodyText, snap.ContentType, snap.BodyBytes)).Muted().FontSize(theme.Metrics.FontSizeS)
	if snap.Truncated {
		ui.Text(c, text.ResponseTruncated).Muted().FontSize(theme.Metrics.FontSizeS)
	}
	if snap.BodyPreview != "" {
		ui.Paragraph(c, snap.BodyPreview, 0).FillWidth().Mono().FontSize(theme.Metrics.FontSizeS)
	}
}

func (a *App) historyTimelineTab(c ui.C, item historyRow) {
	text := a.S.History
	var phases []model.Phase
	if item.entry.Response != nil {
		phases = item.entry.Response.Timeline
	}
	total := item.entry.Duration
	synthesized := len(phases) == 0
	if synthesized {
		if total <= 0 {
			// A pre-transport failure has no phases; explain it instead of
			// claiming the response snapshot is missing.
			if item.entry.Error != "" {
				ui.Paragraph(c, text.TimelineFailed, 0).Muted().FillWidth()
			} else {
				ui.Paragraph(c, text.NoSnapshot, 0).Muted().FillWidth()
			}
			return
		}
		phases = []model.Phase{{Duration: total}}
	}
	a.phaseWaterfall(c, phases, timelineSpan(phases, total))
	if synthesized {
		ui.Paragraph(c, text.NoSnapshot, 0).Muted().FillWidth()
	}
}

// historyEventsTab lists the request lifecycle with the same renderer the
// workbench response area uses.
func (a *App) historyEventsTab(c ui.C, item historyRow) {
	entry := item.entry
	var phases []model.Phase
	if entry.Response != nil {
		phases = entry.Response.Timeline
	}
	a.lifecycleEvents(c, lifecycleInput{
		Start:      entry.At,
		Method:     entry.Request.Method,
		URL:        entry.Request.URL,
		StatusCode: entry.StatusCode,
		Status:     item.status,
		Duration:   entry.Duration,
		Error:      entry.Error,
		Timeline:   phases,
	})
}

func (a *App) openHistory(entry model.HistoryEntry, resend bool) {
	entry.OmitCredentials()
	tab := a.NewTab()
	id := tab.Request.ID
	tab.Request = entry.Request.Clone()
	tab.Request.ID = id
	tab.Dirty = true
	a.Main = PageWorkbench
	if entry.CredentialsOmitted {
		a.Toast(a.S.History.Open, a.S.History.CredentialsOmitted, ui.ToastWarning)
		return
	}
	if resend {
		a.Send(tab)
	}
}

func (a *App) copyHistoryURL(url string) {
	if err := app.SetClipboardText(url); err != nil {
		a.Toast(a.S.History.CopyError, err.Error(), ui.ToastError)
	}
}

func (a *App) deleteHistory(id string) {
	if err := a.Svc.History.Delete(id); err != nil {
		a.Toast(a.S.History.Error, err.Error(), ui.ToastError)
	}
}
