package gui

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// tabsState is the tab bar's UI state. Owned by the tabs PR.
type tabsState struct {
	confirm       bool
	revealedID    int
	revealedWidth float32
	// Tab IDs keep pending closes stable as earlier tabs disappear.
	pending  []int
	menu     bool
	closed   []closedRequestTab
	drag     ui.DragState
	bindings []requestTabBinding
	drop     func(source, target gfx.ID)
}

type closedRequestTab struct {
	kind         tabKind
	targetID     string
	section      collectionSettingsSection
	request      model.Request
	collectionID string
	dirty        bool
}

type requestTabBinding struct {
	hit gfx.ID
	id  int
}

const requestTabWidth float32 = 184
const tabCountIcon float32 = 12

// tabBar declares the strip of open request tabs above the editor.
func (a *App) tabBar(c ui.C) {
	s := &a.tabBarState
	if s.drop == nil {
		s.drop = func(source, target gfx.ID) {
			var from, to int
			for _, binding := range s.bindings {
				if binding.hit == source {
					from = binding.id
				}
				if binding.hit == target {
					to = binding.id
				}
			}
			// Viva 0.6 calls drop outside declaration and outside an event
			// paint, where c.After is ignored. Moving here is already safe.
			a.reorderRequestTab(from, to)
		}
	}
	s.bindings = s.bindings[:0]
	if ui.Shortcut(c, ui.Primary, "t") {
		c.After(a.newRequestTabWithClipboardImport)
	}
	if ui.Shortcut(c, ui.Primary|ui.Shift, "t") {
		c.After(a.reopenRequestTab)
	}
	if ui.Shortcut(c, ui.Primary, "w") {
		id := a.Active().ID
		c.After(func() { a.closeRequestTabs(id, false) })
	}
	if ui.Shortcut(c, ui.Ctrl, "tab") {
		a.active = (a.active + 1) % len(a.Tabs())
	}
	if ui.Shortcut(c, ui.Ctrl|ui.Shift, "tab") {
		a.active = (a.active + len(a.Tabs()) - 1) % len(a.Tabs())
	}

	theme := c.Theme()
	height := requestStripHeight
	const newTabSize = TabBarHeight
	// Fixed widths so scrolling does not resize the controls as hidden counts change.
	const tabSideButtonWidth float32 = 30
	const tabMergedWidth float32 = 36
	small := tabCountFontSize(theme)
	countText := strconv.Itoa(len(a.Tabs()))
	overflowWidth := newTabSize + 2*tabSideButtonWidth + tabMergedWidth + 5*Space1
	stripWidth := c.Bounds().Width - RailWidth - a.sideSplit.Pos - Space2 - rightRailWidth
	tabsWidth := float32(len(a.Tabs()))*(requestTabWidth+Space1) + Space3
	overflow := tabsWidth+newTabSize+Space1 > stripWidth
	viewportWidth := stripWidth
	if overflow {
		viewportWidth = max(0, stripWidth-overflowWidth)
	} else {
		s.menu = false
	}
	ui.Column(c).FillWidth().Height(height).Shrink(0).Background(theme.Card).Children(func() {
		ui.Row(c).FillWidth().Grow(1).Items(ui.Center).Children(func() {
			area := ui.Scroll(c).Grow(1).FillHeight().Sideways()
			// Keep the selected tab visible after shortcuts, opens, and duplication.
			scroll := area.ScrollState()
			maxOffset := max(0, tabsWidth-viewportWidth)
			if !overflow {
				scroll.ScrollToX(0)
			} else if viewportWidth > 0 && (s.revealedID != a.Active().ID || s.revealedWidth != viewportWidth) {
				left := float32(a.active) * (requestTabWidth + Space1)
				right := left + Space2 + requestTabWidth
				scroll.ScrollToX(min(maxOffset, min(left, max(scroll.OffsetX, right-viewportWidth))))
			}
			s.revealedID, s.revealedWidth = a.Active().ID, viewportWidth
			area.Children(func() {
				ui.Row(c).Height(height).PadX(Space2).Gap(Space1).Items(ui.Center).Children(func() {
					for i, t := range a.Tabs() {
						tc := c.KeyInt(t.ID)
						title := a.requestTabTitle(t)
						background, foreground, border := theme.Card, theme.MutedForeground, theme.Border.WithAlpha(0)
						if i == a.active {
							background, foreground, border = theme.Accent, theme.AccentForeground, theme.Primary.WithAlpha(0.24)
						}
						row := ui.Row(tc).Width(requestTabWidth).Shrink(0).Height(requestTabHeight).PadX(Space2).Gap(Space1).Items(ui.Center)
						row.Radius(theme.Metrics.RadiusControl).Background(background).Border(1, border).
							Hover(ui.Look{}.Background(theme.Hover).Border(border)).
							Pressed(ui.Look{}.Background(theme.Secondary).Border(border)).
							Focus(ui.Look{}.Ring(2, theme.Ring)).Transition()
						var id gfx.ID
						row.Children(func() {
							id = ui.ID(tc.Part("tab"))
							s.bindings = append(s.bindings, requestTabBinding{hit: id, id: t.ID})
							row.Hit(id, title).DragSource(&s.drag).DropTarget(&s.drag, nil, s.drop)
							if s.drag.Dragging() && s.drag.Target() == id {
								row.Background(theme.Accent)
							}
							if t.Kind == collectionSettingsTabKind {
								kind := a.S.Collections.Settings
								if t.TargetID != "" {
									kind = a.S.Collections.FolderSettings
								}
								row.Tooltip(kind)
								ui.Icon(tc, icons.Folder).Size(compactIconSize, compactIconSize).Color(theme.MutedForeground)
							} else {
								row.Tooltip(a.tabHint(t, title))
								a.MethodBadge(tc, t.Request.Method)
							}
							caption := title
							if t.Kind == requestTabKind && t.Request.Name == "" && t.Request.URL != "" {
								caption = compactTabURL(t.Request.URL)
							}
							if t.Kind == collectionSettingsTabKind {
								caption = a.collectionSettingsName(t)
							}
							label := ui.Text(tc, caption).Basis(0).Grow(1).TextCenter().Ellipsis().Color(foreground).FontSize(theme.Metrics.FontSizeM)
							if i == a.active {
								label.Bold()
							}
							const closeSize = Space4 + Space1
							ui.Stack(tc).Size(closeSize, closeSize).Shrink(0).Children(func() {
								close := ui.ButtonBase(tc, a.S.Tabs.Close).Tooltip(a.S.Tabs.Close).Size(closeSize, closeSize).
									Radius(theme.Metrics.RadiusControl).Hover(ui.Look{}.Background(theme.Hover)).
									Pressed(ui.Look{}.Background(theme.Muted)).Focus(ui.Look{}.Ring(Space1/2, theme.Ring)).Transition()
								close.Children(func() {
									ui.Stack(tc).Fill().Center().Children(func() {
										if t.Dirty {
											mark := theme.Primary
											if t.Kind == requestTabKind && !a.requestTabPersisted(t) {
												mark = a.palette.Warning
											}
											ui.Row(tc).Fill().Center().StateFrom(row).Hover(ui.Look{}.Opacity(0)).Focus(ui.Look{}.Opacity(0)).Children(func() {
												ui.Text(tc, a.S.Tabs.DirtySymbol).FontSize(Space2).Color(mark).
													StateFrom(close).Hover(ui.Look{}.Opacity(0)).Focus(ui.Look{}.Opacity(0))
											})
										}
										ui.Icon(tc, icons.X).Size(compactIconSize, compactIconSize).Color(theme.MutedForeground).Opacity(0).
											StateFrom(row).Hover(ui.Look{}.Opacity(1)).Focus(ui.Look{}.Opacity(1))
										ui.Icon(tc, icons.X).Size(compactIconSize, compactIconSize).Color(theme.MutedForeground).Opacity(0).
											StateFrom(close).Hover(ui.Look{}.Opacity(1)).Focus(ui.Look{}.Opacity(1))
									})
								})
								if close.Clicked() {
									c.After(func() { a.closeRequestTabs(t.ID, false) })
								}
							})
						})
						if canvas := c.Canvas(); canvas != nil {
							if event, ok := canvas.PointerOn(id); ok && event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonMiddle {
								canvas.Consume()
								c.After(func() { a.closeRequestTabs(t.ID, false) })
							}
						}
						if row.Clicked() {
							c.After(func() { a.active = i })
						}
						ui.ContextMenu(tc, row, func(menu *ui.MenuItems) {
							if menu.Item(a.S.Tabs.Close).Clicked() {
								c.After(func() { a.closeRequestTabs(t.ID, false) })
							}
							if menu.Item(a.S.Tabs.CloseOthers).Clicked() {
								c.After(func() { a.closeRequestTabs(t.ID, true) })
							}
							if menu.Item(a.S.Tabs.CloseRight).Clicked() {
								c.After(func() {
									rightOf := a.requestTabIndex(t.ID)
									a.closeRequestTabsMatching(func(index int, _ *Tab) bool { return index > rightOf })
								})
							}
							if menu.Item(a.S.Tabs.CloseSaved).Clicked() {
								c.After(func() { a.closeRequestTabsMatching(func(_ int, tab *Tab) bool { return tab.CollectionID != "" }) })
							}
							menu.Separator()
							if menu.Item(a.S.Tabs.Duplicate).Clicked() {
								c.After(func() {
									if t.Kind == collectionSettingsTabKind {
										a.openCollectionSettings(collectionNode{collectionID: t.CollectionID, id: t.TargetID}, a.collections.settings[t.ID].section)
										return
									}
									copy := a.NewTab()
									copy.Request = t.Request.Clone()
									copy.Request.ID = storage.NewID()
									copy.CollectionID, copy.Dirty = t.CollectionID, true
								})
							}
							if menu.Item(a.S.Tabs.CopyURL).Disabled(t.Kind != requestTabKind || t.Request.URL == "").Clicked() {
								c.After(func() {
									if err := app.SetClipboardText(t.Request.URL); err != nil {
										a.Toast(a.S.Tabs.CopyError, err.Error(), ui.ToastError)
									}
								})
							}
						})
					}
					if !overflow {
						a.tabBarNewButton(c, newTabSize)
					}
				})
			})
			if overflow {
				ui.Row(c.Key("overflow-controls")).Width(overflowWidth).Shrink(0).PadX(Space1).Gap(Space1).Items(ui.Center).Children(func() {
					a.tabBarNewButton(c, newTabSize)
					offset := min(scroll.OffsetX, maxOffset)
					hiddenLeft, hiddenRight := hiddenTabCounts(offset, viewportWidth, len(a.Tabs()))
					ui.Row(c).Gap(Space1).Items(ui.Center).Children(func() {
						a.tabScrollButton(c, icons.ChevronLeft, a.S.Tabs.ScrollLeft, fmt.Sprintf(a.S.Tabs.HiddenLeft, hiddenLeft), hiddenLeft, tabSideButtonWidth, newTabSize, small, false, offset <= 0, func() {
							scroll.ScrollToX(offset - requestTabWidth - Space1)
						})
						a.tabScrollButton(c, icons.ChevronRight, a.S.Tabs.ScrollRight, fmt.Sprintf(a.S.Tabs.HiddenRight, hiddenRight), hiddenRight, tabSideButtonWidth, newTabSize, small, true, offset >= maxOffset, func() {
							scroll.ScrollToX(min(maxOffset, offset+requestTabWidth+Space1))
						})
					})
					countTip := fmt.Sprintf(a.S.Tabs.Count, len(a.Tabs()))
					more := ui.ButtonBase(c, a.S.Tabs.AllTabs).Size(tabMergedWidth, newTabSize).
						Radius(theme.Metrics.RadiusControl).Tooltip(countTip).
						Hover(ui.Look{}.Background(theme.Hover)).
						Pressed(ui.Look{}.Background(theme.Secondary)).
						Focus(ui.Look{}.Ring(2, theme.Ring))
					more.Children(func() {
						ui.Row(c).Fill().Center().Gap(1).Children(func() {
							ui.Text(c, countText).FontSize(small).Color(theme.MutedForeground)
							ui.Icon(c, icons.ChevronDown).Size(tabCountIcon, tabCountIcon).Color(theme.Foreground)
						})
					})
					if more.Clicked() {
						s.menu = !s.menu
					}
					ui.Menu(c, more, &s.menu, func(menu *ui.MenuItems) {
						menu.Unpainted()
						menu.WidthRange(Space6*9, Space6*12)
						menu.RowHeight(TabBarHeight)
						menu.DrawPanel(func(canvas *gfx.Canvas, bounds gfx.Rect, theme gfx.Theme) {
							radius := theme.Metrics.RadiusSurface
							canvas.Elevate(bounds, radius, gfx.ShadowSM)
							canvas.RoundedBorder(bounds, radius, 1, theme.Border, methodMenuFill(&theme))
						})
						menu.DrawItem(func(parts ui.MenuItemParts) { a.paintTabMenuItem(parts) })
						for i, tab := range a.Tabs() {
							title := a.requestTabTitle(tab)
							if tab.Kind == requestTabKind {
								title = string(tab.Request.Method) + " · " + title
							}
							if menu.Item(title).Chosen(i == a.active).Clicked() {
								c.After(func() {
									a.active = a.requestTabIndex(tab.ID)
									a.tabBarState.revealedID = 0
								})
							}
						}
					})
				})
			}
		})
		ui.Slot(c).Absolute().Left(-Space1).Right(0).Bottom(0).Height(1).Background(theme.Border)
	})

	ui.Modal(c, &s.confirm, a.S.Tabs.ConfirmTitle, func() {
		ui.Wrap(c, a.S.Tabs.ConfirmDiscard)
		if len(s.pending) > 0 {
			if i := a.requestTabIndex(s.pending[0]); i >= 0 {
				ui.Text(c, a.requestTabTitle(a.Tabs()[i])).Ellipsis()
			}
		}
	}, func() {
		if ui.Button(c, a.S.Tabs.Cancel).Outline().Clicked() {
			s.confirm = false
		}
		if ui.Button(c, a.S.Tabs.Discard).Destructive().Clicked() {
			c.After(func() {
				s.confirm = false
				if len(s.pending) > 0 {
					a.discardRequestTab(s.pending[0])
					s.pending = s.pending[1:]
				}
				a.continueClosingTabs()
			})
		}
	})
	if !s.confirm {
		s.pending = s.pending[:0]
	}
}

// tabMenuMethodWidth is the column shared by every method in the tab menu,
// so GET and OPTIONS start the title at the same place.
func tabMenuMethodWidth(canvas *gfx.Canvas, size float32) float32 {
	var widest float32
	for _, method := range model.Methods {
		widest = max(widest, canvas.TextWidthWeight(string(method), size, themes.WeightSemibold))
	}
	return max(widest, canvas.TextWidthWeight("WS", size, themes.WeightSemibold))
}

func (a *App) paintTabMenuItem(parts ui.MenuItemParts) {
	theme := &parts.Theme
	pill := parts.Rect.Inset(gfx.Insets{Left: Space1, Right: Space1, Top: 1, Bottom: 1})
	switch {
	case parts.Selected:
		parts.Canvas.Rounded(pill, theme.Metrics.RadiusControl, theme.Accent)
	case parts.Active:
		parts.Canvas.Rounded(pill, theme.Metrics.RadiusControl, theme.Hover)
	}
	check := compactIconSize - 2
	text := theme.Foreground
	if parts.Selected {
		text = theme.AccentForeground
	}
	method, title, colored := strings.Cut(parts.Label, " · ")
	x := pill.X + Space2
	limit := pill.Right() - Space2
	if parts.Selected {
		limit -= check + Space1
	}
	if colored {
		color := a.palette.MethodColor(model.Method(method))
		width := tabMenuMethodWidth(parts.Canvas, theme.Metrics.FontSizeM)
		parts.Canvas.Label(method, gfx.Rect{X: x, Y: pill.Y, Width: width, Height: pill.Height}, gfx.TextStyle{
			Size: theme.Metrics.FontSizeM, Weight: themes.WeightSemibold, Color: color,
		})
		x += width + Space1
		dot := parts.Canvas.TextWidthWeight("·", theme.Metrics.FontSizeM, gfx.WeightRegular)
		parts.Canvas.Label("·", gfx.Rect{X: x, Y: pill.Y, Width: dot, Height: pill.Height}, gfx.TextStyle{
			Size: theme.Metrics.FontSizeM, Color: theme.MutedForeground,
		})
		x += dot + Space1
		method = title
	}
	weight := gfx.WeightRegular
	if parts.Selected {
		weight = themes.WeightSemibold
	}
	parts.Canvas.Label(method, gfx.Rect{X: x, Y: pill.Y, Width: max(0, limit-x), Height: pill.Height}, gfx.TextStyle{
		Size: theme.Metrics.FontSizeM, Weight: weight, Color: text,
	})
	if parts.Selected {
		parts.Canvas.DrawIcon(icons.Check, gfx.Rect{
			X: pill.Right() - Space2 - check, Y: pill.Y + (pill.Height-check)/2, Width: check, Height: check,
		}, theme.Primary)
	}
}

func tabCountFontSize(theme *ui.Theme) float32 {
	size := theme.Metrics.FontSizeS - 2
	if size < 9 {
		size = 9
	}
	return size
}

// hiddenTabCounts is how many tabs sit fully outside the sideways viewport.
func hiddenTabCounts(offset, viewport float32, n int) (left, right int) {
	if n <= 0 || viewport <= 0 {
		return 0, 0
	}
	step := requestTabWidth + Space1
	visibleRight := offset + viewport
	for i := 0; i < n; i++ {
		tabLeft := Space1 + float32(i)*step
		tabRight := tabLeft + requestTabWidth
		switch {
		case tabRight <= offset+0.5:
			left++
		case tabLeft >= visibleRight-0.5:
			right++
		}
	}
	return left, right
}

func (a *App) tabScrollButton(c ui.C, icon gfx.Icon, label, tip string, hidden int, width, height, font float32, numberFirst, disabled bool, click func()) {
	theme := c.Theme()
	button := ui.ButtonBase(c, label).Size(width, height).Radius(theme.Metrics.RadiusControl).Tooltip(tip).
		Hover(ui.Look{}.Background(theme.Hover)).
		Pressed(ui.Look{}.Background(theme.Secondary)).
		Focus(ui.Look{}.Ring(2, theme.Ring))
	if disabled {
		button.Disabled(true)
	}
	button.Children(func() {
		ui.Row(c).Fill().Center().Gap(0).Children(func() {
			if numberFirst {
				ui.Text(c, strconv.Itoa(hidden)).FontSize(font).Color(theme.MutedForeground)
				ui.Icon(c, icon).Size(tabCountIcon, tabCountIcon).Color(theme.Foreground)
				return
			}
			ui.Icon(c, icon).Size(tabCountIcon, tabCountIcon).Color(theme.Foreground)
			ui.Text(c, strconv.Itoa(hidden)).FontSize(font).Color(theme.MutedForeground)
		})
	})
	if !disabled && button.Clicked() {
		click()
	}
}

func (a *App) tabBarNewButton(c ui.C, size float32) {
	shortcut := "Ctrl+T"
	if a.Platform == "darwin" {
		shortcut = "⌘T"
	}
	if ui.Button(c, "").Icon(icons.Plus).Label(a.S.Tabs.New).Tooltip(a.S.Tabs.New+"  "+shortcut).
		Ghost().IconOnly().Size(size, size).Clicked() {
		c.After(a.newRequestTabWithClipboardImport)
	}
}

func compactTabURL(raw string) string {
	base, _, _ := strings.Cut(raw, "?")
	base, _, _ = strings.Cut(base, "#")
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		if u.Path == "" || u.Path == "/" {
			return u.Host
		}
		base = u.EscapedPath()
	}
	path := strings.TrimRight(base, "/")
	if i := strings.LastIndex(path, "/"); i > 0 && strings.HasPrefix(path, "/") {
		return "…" + path[i:]
	}
	return base
}

func (a *App) tabHint(t *Tab, fallback string) string {
	hint := t.Request.URL
	if hint == "" {
		hint = fallback
	}
	if t.CollectionID != "" {
		for _, n := range a.collections.all {
			if n.collectionID == t.CollectionID && n.id == "" {
				return n.name + " · " + hint
			}
		}
	}
	return hint
}

func (a *App) requestTabTitle(t *Tab) string {
	if t.Kind == collectionSettingsTabKind {
		return a.collectionSettingsTitle(t)
	}
	if t.Request.Name != "" {
		return t.Request.Name
	}
	if t.Request.URL != "" {
		return t.Request.URL
	}
	return a.S.Tabs.Title
}

func (a *App) requestTabIndex(id int) int {
	for i, t := range a.Tabs() {
		if t.ID == id {
			return i
		}
	}
	return -1
}

func (a *App) closeRequestTabs(id int, others bool) {
	a.closeRequestTabsMatching(func(_ int, tab *Tab) bool {
		if others {
			return tab.ID != id
		}
		return tab.ID == id
	})
}

func (a *App) closeRequestTabsMatching(match func(int, *Tab) bool) {
	s := &a.tabBarState
	s.pending = s.pending[:0]
	for i, tab := range a.Tabs() {
		if match(i, tab) {
			s.pending = append(s.pending, tab.ID)
		}
	}
	a.continueClosingTabs()
}

func (a *App) continueClosingTabs() {
	s := &a.tabBarState
	for len(s.pending) > 0 {
		id := s.pending[0]
		if i := a.requestTabIndex(id); i >= 0 {
			a.syncCollectionSettingsDirty(a.Tabs()[i])
			if a.Tabs()[i].Dirty && !a.Svc.Settings.Get().DisableCloseConfirmation {
				s.confirm = true
				return
			}
		}
		a.discardRequestTab(id)
		s.pending = s.pending[1:]
	}
	s.confirm = false
}

func (a *App) discardRequestTab(id int) {
	if i := a.requestTabIndex(id); i >= 0 {
		tab := a.Tabs()[i]
		s := &a.tabBarState
		if len(s.closed) == 10 {
			s.closed = append(s.closed[:0], s.closed[1:]...)
		}
		closed := closedRequestTab{kind: tab.Kind, targetID: tab.TargetID, request: tab.Request.Clone(), collectionID: tab.CollectionID, dirty: tab.Dirty}
		if tab.Kind == collectionSettingsTabKind {
			closed.section = a.collections.settings[tab.ID].section
		}
		s.closed = append(s.closed, closed)
		a.Cancel(a.Tabs()[i])
		a.CloseTab(i)
	}
}

func (a *App) reopenRequestTab() {
	s := &a.tabBarState
	if len(s.closed) == 0 {
		return
	}
	last := s.closed[len(s.closed)-1]
	s.closed[len(s.closed)-1] = closedRequestTab{}
	s.closed = s.closed[:len(s.closed)-1]
	if last.kind == collectionSettingsTabKind {
		a.openCollectionSettings(collectionNode{collectionID: last.collectionID, id: last.targetID}, last.section)
		return
	}
	tab := a.NewTab()
	tab.Request, tab.CollectionID, tab.Dirty = last.request, last.collectionID, last.dirty
	a.Main = PageWorkbench
}

func (a *App) reorderRequestTab(fromID, toID int) {
	from, to := a.requestTabIndex(fromID), a.requestTabIndex(toID)
	if from < 0 || to < 0 || from == to {
		return
	}
	active, moved := a.Active(), a.tabs[from]
	if from < to {
		copy(a.tabs[from:to], a.tabs[from+1:to+1])
	} else {
		copy(a.tabs[to+1:from+1], a.tabs[to:from])
	}
	a.tabs[to] = moved
	a.active = a.requestTabIndex(active.ID)
	a.tabBarState.revealedID = 0
}

func (a *App) newRequestTabWithClipboardImport() {
	a.NewTab()
	a.importClipboardCurlIntoNewTab()
}

// requestTabPersisted reports whether this tab edits a request already stored
// in its collection. A new or duplicated request is still a draft until saved.
func (a *App) requestTabPersisted(t *Tab) bool {
	if t == nil || t.Kind != requestTabKind || t.CollectionID == "" || t.Request.ID == "" {
		return false
	}
	col, ok := a.Svc.Collections.Get(t.CollectionID)
	if !ok {
		return false
	}
	found := false
	model.WalkRequests(col.Items, func(r *model.Request) {
		if r.ID == t.Request.ID {
			found = true
		}
	})
	return found
}

// OpenRequest shows req (from history or a collection) for editing.
// collectionID is where it is stored, or "" when it is not saved.
func (a *App) OpenRequest(req model.Request, collectionID string) {
	a.Main = PageWorkbench
	if req.ID != "" {
		for i, t := range a.Tabs() {
			if t.Kind == requestTabKind && t.Request.ID == req.ID {
				a.active = i
				return
			}
		}
	}
	t := a.Active()
	if t.Kind != requestTabKind || t.Request.URL != "" || t.Dirty || t.Response != nil || t.Sending {
		t = a.NewTab()
	}
	t.Request = req.Clone()
	t.CollectionID = collectionID
	t.Response, t.Err, t.Tests, t.Dirty = nil, "", nil, false
}
