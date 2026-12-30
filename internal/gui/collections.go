package gui

import (
	"encoding/json"
	"fmt"
	"iter"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/apix/apix/internal/gui/icons"
	"github.com/apix/apix/internal/gui/themes"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// collectionsState is the collections pane's and save dialog's UI state.
// Owned by the collections PR.
type collectionsState struct {
	tree                            ui.TreeState
	all, visible                    []collectionNode
	closed                          map[string]bool
	keys                            map[string]int
	nextKey                         int
	ready                           bool
	label                           func(int) string
	actionsFormat                   string
	countFormat                     string
	filter, appliedFilter           string
	addOpen, rowMenuOpen            bool
	rowMenuID                       string
	selected                        collectionNode
	activeCollection, activeRequest string
	activeSettings                  bool
	settings                        map[int]*collectionSettingsDraft

	dialogOpen bool
	dialog     collectionDialog
	target     collectionNode
	name       string

	saveOpen                             bool
	saveTab                              *Tab
	saveName, saveCollection, saveFolder string
	saveTree                             ui.TreeState
	saveFolders                          []collectionNode
	saveFoldersClosed                    map[string]bool
}

type collectionNode struct {
	collectionID, id, parentID, name string
	actions                          string
	countLabel                       string
	method                           model.Method
	depth, key                       int
	requests                         int
	branch                           bool
}

type collectionDialog uint8

const (
	collectionFolder collectionDialog = iota
	collectionRename
	collectionDelete
)

func (s *collectionsState) node(i int) ui.TreeNode {
	n := s.visible[i]
	return ui.TreeNode{Depth: n.depth, Branch: n.branch, Expanded: s.filter != "" || !s.closed[s.nodeKey(n)], Selected: n.branch == s.activeSettings && n.collectionID == s.activeCollection && n.id == s.activeRequest}
}

func (s *collectionsState) nodeKey(n collectionNode) string { return n.collectionID + "/" + n.id }
func (s *collectionsState) rowKey(i int) int                { return s.visible[i].key }
func (s *collectionsState) rowLabel(i int) string           { return s.visible[i].name }

func foldersFirst(items []model.Item) iter.Seq[model.Item] {
	return func(yield func(model.Item) bool) {
		for _, folders := range []bool{true, false} {
			for _, item := range items {
				if (item.Type == model.ItemFolder) == folders && !yield(item) {
					return
				}
			}
		}
	}
}

// sameItems compares the service's hierarchy with the cached descriptions without
// allocating another flattened tree. Request contents are read fresh on opening.
func (s *collectionsState) sameItems(colID, parentID string, items []model.Item, at *int, depth int) bool {
	for item := range foldersFirst(items) {
		method := model.Method("")
		if item.Request != nil {
			method = item.Request.Method
		}
		if *at >= len(s.all) {
			return false
		}
		n := s.all[*at]
		if n.collectionID != colID || n.id != item.ID || n.parentID != parentID || n.name != item.Name || n.method != method || n.depth != depth || n.branch != (item.Type == model.ItemFolder) {
			return false
		}
		*at++
		if !s.sameItems(colID, item.ID, item.Items, at, depth+1) {
			return false
		}
	}
	return true
}

func (s *collectionsState) matches(cols []model.Collection) bool {
	at := 0
	for _, col := range cols {
		if at >= len(s.all) {
			return false
		}
		n := s.all[at]
		if n.collectionID != col.ID || n.id != "" || n.name != col.Name {
			return false
		}
		at++
		if !s.sameItems(col.ID, "", col.Items, &at, 1) {
			return false
		}
	}
	return at == len(s.all)
}

func (s *collectionsState) appendNode(n collectionNode) {
	k := s.nodeKey(n)
	if _, ok := s.keys[k]; !ok {
		s.nextKey++
		s.keys[k] = s.nextKey
	}
	n.key = s.keys[k]
	n.actions = fmt.Sprintf(s.actionsFormat, n.name)
	if n.branch {
		n.countLabel = fmt.Sprintf(s.countFormat, n.requests)
	}
	s.all = append(s.all, n)
}

func (s *collectionsState) appendItems(colID, parentID string, items []model.Item, depth int) {
	for item := range foldersFirst(items) {
		n := collectionNode{collectionID: colID, id: item.ID, parentID: parentID, name: item.Name, depth: depth, branch: item.Type == model.ItemFolder}
		if n.branch {
			http, ws, grpc := collectionRequestCounts(item.Items)
			n.requests = http + ws + grpc
		}
		if item.Request != nil {
			n.method = item.Request.Method
		}
		s.appendNode(n)
		s.appendItems(colID, item.ID, item.Items, depth+1)
	}
}

func (s *collectionsState) flattenVisible() {
	s.visible = s.visible[:0]
	query := strings.ToLower(strings.TrimSpace(s.filter))
	s.appliedFilter = s.filter
	hiddenBelow := -1
	for i, n := range s.all {
		if query != "" {
			match := strings.Contains(strings.ToLower(n.name), query)
			for j := i + 1; !match && j < len(s.all) && s.all[j].depth > n.depth; j++ {
				match = strings.Contains(strings.ToLower(s.all[j].name), query)
			}
			if match {
				s.visible = append(s.visible, n)
			}
			continue
		}
		if hiddenBelow >= 0 && n.depth > hiddenBelow {
			continue
		}
		hiddenBelow = -1
		s.visible = append(s.visible, n)
		if n.branch && s.closed[s.nodeKey(n)] {
			hiddenBelow = n.depth
		}
	}
}

func (a *App) refreshCollections() {
	s := &a.collections
	if !s.ready {
		if s.closed == nil {
			s.closed = make(map[string]bool)
		}
		s.keys = make(map[string]int)
		s.tree.Node, s.tree.Key, s.label = s.node, s.rowKey, s.rowLabel
		s.tree.RowHeight = collectionRowHeight
		s.tree.Indent = collectionIndent
		s.tree.CanDrop = s.canDrop

	}
	cols := a.Svc.Collections.List()
	if s.ready && s.actionsFormat == a.S.Collections.Actions && s.countFormat == a.S.Collections.SidebarCount && s.matches(cols) {
		return
	}
	s.ready = true
	s.actionsFormat = a.S.Collections.Actions
	s.countFormat = a.S.Collections.SidebarCount
	s.all = s.all[:0]
	for _, col := range cols {
		http, ws, grpc := collectionRequestCounts(col.Items)
		s.appendNode(collectionNode{collectionID: col.ID, name: col.Name, branch: true, requests: http + ws + grpc})
		s.appendItems(col.ID, "", col.Items, 1)
	}
	branches := make(map[string]bool)
	for _, n := range s.all {
		if n.branch {
			branches[s.nodeKey(n)] = true
		}
	}
	for key := range s.closed {
		if !branches[key] {
			delete(s.closed, key)
		}
	}
	// Deletion and external imports can invalidate the creation menu's target.
	selected := collectionNode{}
	for _, n := range s.all {
		if n.collectionID == s.selected.collectionID && n.id == s.selected.id {
			selected = n
			break
		}
	}
	s.selected = selected
	s.flattenVisible()
}

// collectionChevron is the leading band the tree reserves on folder rows for
// their disclosure arrow. A child request sits one indent deeper without an
// arrow, so padding it by the remainder lines its method badge directly under
// its parent folder icon while keeping every folder icon tight against its name.
const collectionChevron = 24

// collectionBadges returns the badge column per tree depth: the widest method
// pill among the requests visible there, and never wider than one folder icon.
// Only request rows use it, so a long method aligns the names beside it without
// ever moving the name of a folder away from its own icon.
func collectionBadges(c ui.C, nodes []collectionNode) []float32 {
	theme := c.Theme()
	style := gfx.TextStyle{Size: theme.Metrics.FontSizeS, Weight: themes.WeightSemibold, Mono: true}
	icon := compactIconSize
	widths := []float32{icon}
	for _, n := range nodes {
		if n.branch {
			continue
		}
		// The pill adds PadX on both sides; the cushion keeps a rounding difference
		// from clipping the widest method.
		width := c.Canvas().TextWidthStyle(string(n.method), style) + 2*Space1 + Space1/2
		for len(widths) <= n.depth {
			widths = append(widths, icon)
		}
		if width > widths[n.depth] {
			widths[n.depth] = width
		}
	}
	return widths
}

// collectionBadge is node n's column within its depth.
func collectionBadge(widths []float32, n collectionNode) float32 {
	return widths[min(n.depth, len(widths)-1)]
}

// collectionsPane shows the collection tree; choosing a request opens it.
func (a *App) collectionsPane(c ui.C) {
	a.refreshCollections()
	s, text, theme := &a.collections, a.S.Collections, c.Theme()
	s.activeCollection, s.activeRequest = a.Active().CollectionID, a.Active().Request.ID
	s.activeSettings = a.Active().Kind == collectionSettingsTabKind
	if s.activeSettings {
		s.activeRequest = a.Active().TargetID
	}
	ui.Column(c).Fill().Pad(Space3).Gap(Space2).Children(func() {
		a.studioSidebarHeader(c, icons.Send, a.S.Shell.APIs, func() {
			add := ui.Button(c, text.Add).Icon(icons.FilePlus).IconOnly().Tooltip(text.Add)
			if add.Clicked() {
				s.addOpen = !s.addOpen
			}
			ui.Menu(c, add, &s.addOpen, func(menu *ui.MenuItems) {
				if menu.Item(text.NewFolder).Icon(icons.Folder).Clicked() {
					n := s.selected
					if !n.branch {
						n.id = n.parentID
					}
					c.After(func() { a.collectionNameDialog(collectionFolder, n) })
				}
				if menu.Item(text.NewRequest).Icon(icons.Send).Clicked() {
					c.After(func() {
						if s.selected.collectionID == "" {
							a.newCollectionTab()
						} else {
							n := s.selected
							if !n.branch {
								n.id = n.parentID
							}
							a.newCollectionRequest(n)
						}
					})
				}
				if menu.Item(text.NewWebSocket).Icon(icons.Activity).Clicked() {
					c.After(func() {
						n := s.selected
						if n.collectionID == "" {
							n.collectionID = a.workspaceCollectionID()
						}
						if !n.branch {
							n.id = n.parentID
						}
						a.newWebSocket(n)
					})
				}
				menu.Separator()
				if menu.Item(a.S.Import.Title).Icon(icons.Download).Clicked() {
					c.After(a.openImportDialog)
				}
			})
		})
		sidebarFilter(c, &s.filter, text.WorkspaceFilter, a.S.Env.ClearSearch)
		// Read the bound string after declaring the editor, before the Tree reads
		// its rows. Text input arrives in a regular repaint rather than a click.
		if s.appliedFilter != s.filter {
			s.flattenVisible()
		}
		if len(s.all) == 0 && s.filter == "" {
			ui.Paragraph(c, text.WorkspaceEmpty, 0).FillWidth().Muted()
		} else if len(s.visible) == 0 {
			ui.Paragraph(c, text.WorkspaceNoMatches, 0).FillWidth().Muted()
		}
		badges := collectionBadges(c, s.visible)
		ui.Tree(c, &s.tree, len(s.visible), s.label, func(i int) {
			n := s.visible[i]
			rc := c.KeyInt(n.key)
			selected := s.node(i).Selected
			// Folder rows get the tree's chevron band while request rows do not; padding
			// a request by the difference aligns its badge under its parent folder icon.
			pad := float32(0)
			if !n.branch {
				pad = max(0, collectionChevron-collectionIndent)
			}
			row := ui.Row(rc).Grow(1).FillHeight().Gap(Space1).PadLeft(pad).Items(ui.Center).Radius(themes.RadiusControl).HitWith(s.tree.RowID(i), n.name, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected})
			if s.tree.Dragging() {
				row.Hover(ui.Look{}).Pressed(ui.Look{}).Focus(ui.Look{})
			} else {
				controlFeedback(row, theme).Tooltip(n.name)
			}
			if selected {
				row.Background(a.palette.TreeSelected).Hover(ui.Look{}.Background(a.palette.TreeSelected.Mix(theme.Primary, 0.06))).DrawOver(func(d *ui.DrawContext) {
					b := d.Rect
					d.Canvas.Rounded(gfx.Rect{X: b.X, Y: b.Y + Space1, Width: 3, Height: b.Height - 2*Space1}, 1.5, d.Theme.Primary)
				})
			}
			row.Children(func() {
				if n.branch {
					icon := icons.Folder
					if !s.closed[s.nodeKey(n)] || s.filter != "" {
						icon = icons.FolderOpen
					}
					ui.Icon(rc, icon).Size(compactIconSize, compactIconSize).Color(theme.MutedForeground).Shrink(0)
				} else {
					ui.Row(rc).Width(collectionBadge(badges, n)).Shrink(0).Items(ui.Center).Children(func() {
						a.MethodBadge(rc, n.method)
					})
				}
				label := ui.Text(rc, n.name).FontSize(theme.Metrics.FontSizeS).Grow(1).Ellipsis()
				if selected {
					label.Bold()
				}
				if n.branch && n.countLabel != "" {
					ui.Text(rc, n.countLabel).Color(a.palette.Placeholder).FontSize(theme.Metrics.FontSizeS).Shrink(0)
				}
				if !n.branch {
					showActions := selected || s.rowMenuOpen && s.rowMenuID == s.nodeKey(n)
					more := ui.ButtonBase(rc, n.actions).Size(Space6, Space6).Shrink(0).Radius(theme.Metrics.RadiusControl)
					if !s.tree.Dragging() {
						controlFeedback(more, theme).Tooltip(n.actions)
					}
					more.Draw(func(d *ui.DrawContext) {
						if !s.tree.Dragging() && (showActions || d.State.Hovered || d.State.FocusVisible || d.Canvas.Hovered() == s.tree.RowID(i)) {
							d.Canvas.DrawIcon(icons.Ellipsis, d.Rect.Inset(gfx.All(Space1)), d.Theme.MutedForeground)
						}
					})
					if more.Clicked() {
						s.selected, s.rowMenuID, s.rowMenuOpen = n, s.nodeKey(n), true
					}
					if s.rowMenuID == s.nodeKey(n) {
						ui.Menu(rc, more, &s.rowMenuOpen, func(menu *ui.MenuItems) { a.collectionMenu(c, menu, n) })
					}
				}

			})
			ui.ContextMenu(rc, row, func(menu *ui.MenuItems) { a.collectionMenu(c, menu, n) })
		}).FillWidth().Grow(1).Scrollbars().DrawOver(a.paintCollectionTreeDrag)
		if i, ok := s.tree.Toggled(); ok {
			n := s.visible[i]
			c.After(func() { a.toggleCollectionFolder(n) })
		} else if i, ok := s.tree.Chosen(); ok {
			n := s.visible[i]
			c.After(func() {
				if n.branch {
					a.toggleCollectionFolder(n)
				} else {
					s.selected = n
					a.openCollectionRequest(n)
				}
			})
		}
		if move, ok := s.tree.Dropped(); ok {
			from, to := s.visible[move.From], s.visible[move.To]
			c.After(func() { a.moveCollectionItem(from, to, move.Where) })
		}
	})
}

func (a *App) toggleCollectionFolder(n collectionNode) {
	s := &a.collections
	s.selected = n
	key := s.nodeKey(n)
	s.closed[key] = !s.closed[key]
	if !s.closed[key] {
		at := slices.IndexFunc(s.all, func(node collectionNode) bool { return s.nodeKey(node) == key })
		for i := at + 1; i < len(s.all) && s.all[i].depth > n.depth; i++ {
			if child := s.all[i]; child.branch {
				s.closed[s.nodeKey(child)] = true
			}
		}
	}
	s.flattenVisible()
	a.persistSession()
}

func (a *App) paintCollectionTreeDrag(d *ui.DrawContext) {
	s := &a.collections
	if !s.tree.Dragging() {
		return
	}
	edge, focus := d.Theme.Primary, d.Theme.Ring
	edge.Alpha *= 0.5
	focus.Alpha *= 0.5
	bounds := d.Rect.Inset(gfx.All(-Space1))
	contains := func(p gfx.Point) bool {
		return p.X >= bounds.X && p.X <= bounds.Right() && p.Y >= bounds.Y && p.Y <= bounds.Bottom()
	}
	// Viva has no drop painter hook; remove only its half-strength outlines.
	triangles := d.Canvas.Triangles()
	for i, triangle := range triangles {
		if triangle.Layer != 0 || triangle.Color != edge && triangle.Color != focus {
			continue
		}
		if contains(triangle.Points[0]) && contains(triangle.Points[1]) && contains(triangle.Points[2]) {
			triangles[i].Color.Alpha = 0
		}
	}
	for i, rectangle := range d.Canvas.Rectangles() {
		if rectangle.Layer == 0 && rectangle.Color == focus && contains(gfx.Point{X: rectangle.Bounds.X + rectangle.Bounds.Width/2, Y: rectangle.Bounds.Y + rectangle.Bounds.Height/2}) {
			d.Canvas.Rectangles()[i].Color.Alpha = 0
		}
	}
	drag := s.tree.DragPtr()
	if !drag.GetValid() || drag.GetTarget().Where != ui.TreeDropInside {
		return
	}
	wash := d.Theme.Primary
	wash.Alpha *= 0.05
	for i, rectangle := range d.Canvas.Rectangles() {
		if rectangle.Layer != 0 || rectangle.Color != wash || !contains(gfx.Point{X: rectangle.Bounds.X + rectangle.Bounds.Width/2, Y: rectangle.Bounds.Y + rectangle.Bounds.Height/2}) {
			continue
		}
		r := rectangle.Bounds.Inset(gfx.All(Space1 / 2))
		d.Canvas.Rectangles()[i].Bounds = r
		d.Canvas.Rectangles()[i].Radius = d.Theme.Metrics.RadiusControl
		d.Canvas.Rectangles()[i].Color = d.Fade(d.Theme.Primary.WithAlpha(0.10))
		d.Canvas.Rounded(gfx.Rect{X: r.X, Y: r.Y + Space1, Width: Space1 / 2, Height: r.Height - 2*Space1}, 1, d.Fade(d.Theme.Primary))
	}
}

func (a *App) newCollectionTab() {
	a.NewTab()
	a.Main, a.Section = PageWorkbench, SectionAPIs
}

func (a *App) newGraphQLTab() {
	a.newCollectionTab()
	a.initGraphQLRequest(a.Active())
}

func (s *collectionsState) canDrop(from, to int, where ui.TreeDrop) bool {
	if from < 0 || to < 0 || from >= len(s.visible) || to >= len(s.visible) || from == to {
		return false
	}
	source, target := s.visible[from], s.visible[to]
	if source.id == "" {
		return false
	}
	if where == ui.TreeDropInside {
		return target.branch && !s.underBranch(target.collectionID, source.id, target.id)
	}
	// Beside a row means beside its parent, so the source may cross folders and
	// collections; a folder still cannot land inside its own branch.
	return source.branch == target.branch && target.id != "" && !s.underBranch(target.collectionID, source.id, target.parentID)
}

// underBranch reports whether the row id of collectionID is the branch ancestorID
// or sits beneath it, which is what a move may not do onto itself.
func (s *collectionsState) underBranch(collectionID, ancestorID, id string) bool {
	for current := id; current != ""; {
		if current == ancestorID {
			return true
		}
		found := false
		for _, n := range s.all {
			if n.collectionID == collectionID && n.id == current {
				current, found = n.parentID, true
				break
			}
		}
		if !found {
			return false
		}
	}
	return false
}

// moveCollectionItem drops from beside or inside to. Before/after joins the
// target's parent at that position, which is how a request leaves its folder;
// inside appends to the target folder or to the collection's top level.
func (a *App) moveCollectionItem(from, to collectionNode, where ui.TreeDrop) {
	if from.id == "" {
		return
	}
	appendOnly := where == ui.TreeDropInside
	if appendOnly {
		// A target without an id is a collection row, i.e. its root level.
		if to.id != "" && !to.branch {
			return
		}
	} else if to.id == "" || from.branch != to.branch {
		return
	}
	source, ok := a.Svc.Collections.Get(from.collectionID)
	if !ok {
		return
	}
	source.Items = cloneCollectionItems(source.Items)
	item := model.FindItem(source.Items, from.id)
	if item == nil {
		return
	}
	moved := *item
	folder, destination := to.parentID, &source
	var previous model.Collection
	if appendOnly {
		folder = to.id
	}
	if from.collectionID != to.collectionID {
		other, exists := a.Svc.Collections.Get(to.collectionID)
		if !exists {
			return
		}
		previous = other
		other.Items = cloneCollectionItems(other.Items)
		destination = &other
	}
	if folder != "" && model.FindItem(destination.Items, folder) == nil ||
		!appendOnly && model.FindItem(destination.Items, to.id) == nil {
		return
	}
	var removed bool
	source.Items, removed = model.RemoveItem(source.Items, from.id)
	if !removed {
		return
	}
	index := -1
	if !appendOnly {
		// Read the position after the removal: a source that came out of the same
		// parent would otherwise leave a gap before the target.
		index = collectionIndex(destination.Items, folder, to.id)
		if where == ui.TreeDropAfter && index >= 0 {
			index++
		}
	}
	var inserted bool
	destination.Items, inserted = model.InsertItemAt(destination.Items, folder, moved, index)
	if !inserted || a.collectionError(a.Svc.Collections.Save(*destination)) {
		return
	}
	if destination != &source {
		if a.collectionError(a.Svc.Collections.Save(source)) {
			a.collectionError(a.Svc.Collections.Save(previous))
			return
		}
		for _, tab := range a.tabs {
			if tab.CollectionID == from.collectionID && (tab.Request.ID == moved.ID || model.FindItem(moved.Items, tab.Request.ID) != nil) {
				tab.CollectionID = to.collectionID
			}
		}
	}
	a.revealDroppedBranch(to, appendOnly)
}

// revealDroppedBranch opens what the drop needs visible: the target folder for a
// drop into it, the target's parent for a drop beside it.
func (a *App) revealDroppedBranch(to collectionNode, appendOnly bool) {
	if !appendOnly {
		to.id = to.parentID
	}
	if to.id != "" {
		a.collections.closed[a.collections.nodeKey(to)] = false
	}
	a.refreshCollections()
}

// Copy the hierarchy before mutation: in-memory services may return shared slices.
func cloneCollectionItems(items []model.Item) []model.Item {
	out := append([]model.Item(nil), items...)
	for i := range out {
		out[i].Headers = slices.Clone(out[i].Headers)
		out[i].Items = cloneCollectionItems(out[i].Items)
	}
	return out
}

// collectionIndex is where id sits among the children of parent ("" = top level),
// or -1 when it is not there.
func collectionIndex(items []model.Item, parent, id string) int {
	if parent != "" {
		folder := model.FindItem(items, parent)
		if folder == nil {
			return -1
		}
		items = folder.Items
	}
	return slices.IndexFunc(items, func(item model.Item) bool { return item.ID == id })
}

func (a *App) collectionMenu(c ui.C, menu *ui.MenuItems, n collectionNode) {
	s := a.S.Collections
	if n.branch {
		settingsLabel := s.Settings
		if n.id != "" {
			settingsLabel = s.FolderSettings
		}
		if menu.Item(settingsLabel).Icon(icons.Settings).Clicked() {
			c.After(func() { a.openCollectionSettings(n, collectionSettingsGeneral) })
		}
		if menu.Item(s.NewFolder).Icon(icons.Folder).Clicked() {
			c.After(func() { a.collectionNameDialog(collectionFolder, n) })
		}
		if menu.Item(s.NewRequest).Icon(icons.Send).Clicked() {
			c.After(func() { a.newCollectionRequest(n) })
		}
	} else {
		if menu.Item(s.Open).Clicked() {
			c.After(func() { a.openCollectionRequest(n) })
		}
		if menu.Item(s.Duplicate).Clicked() {
			c.After(func() { a.duplicateCollectionRequest(n) })
		}
		if n.method != webSocketMethod && n.method != model.MethodGRPC {
			if menu.Item(a.S.Request.CopyCURL).Clicked() {
				c.After(func() { a.copyCollectionRequestCURL(n) })
			}
		}
	}
	if menu.Item(s.Rename).Icon(icons.Pencil).Clicked() {
		c.After(func() { a.collectionNameDialog(collectionRename, n) })
	}
	if menu.Item(s.Delete).Icon(icons.Trash2).Destructive().Clicked() {
		c.After(func() { a.collectionNameDialog(collectionDelete, n) })
	}
}

func (a *App) collectionError(err error) bool {
	if err == nil {
		return false
	}
	a.Toast(a.S.Common.Error, err.Error(), ui.ToastError)
	return true
}

func (a *App) openCollectionRequest(n collectionNode) {
	if col, ok := a.Svc.Collections.Get(n.collectionID); ok {
		if item := model.FindItem(col.Items, n.id); item != nil && item.Request != nil {
			a.OpenRequest(*item.Request, n.collectionID)
			a.Main, a.Section = PageWorkbench, SectionAPIs
		}
	}
}

func (a *App) newCollectionRequest(n collectionNode) {
	a.createCollectionRequest(n, false)
}

func (a *App) newCollectionGraphQLRequest(n collectionNode) {
	a.createCollectionRequest(n, true)
}

func (a *App) createCollectionRequest(n collectionNode, graphQL bool) {
	r := model.NewRequest(storage.NewID())
	r.Auth.Type = model.AuthInherit
	r.Name = a.S.Collections.NewRequest
	if graphQL {
		r.Name = a.S.Collections.NewGraphQL
		initGraphQLBody(&r)
	}
	if a.saveNewCollectionRequest(n, r) && graphQL {
		a.requestTab(a.Active()).section = requestBody
	}
}

func (a *App) saveNewCollectionRequest(n collectionNode, request model.Request) bool {
	stored, err := a.Svc.Collections.SaveRequest(n.collectionID, n.id, request)
	if a.collectionError(err) {
		return false
	}
	a.collections.closed[a.collections.nodeKey(n)] = false
	a.refreshCollections()
	a.OpenRequest(stored, n.collectionID)
	a.Main, a.Section = PageWorkbench, SectionAPIs
	return true
}

func (a *App) copyCollectionRequestCURL(n collectionNode) {
	if tab := a.findCollectionRequestTab(n.collectionID, n.id); tab != nil {
		a.copyRequestCURL(tab)
		return
	}
	col, ok := a.Svc.Collections.Get(n.collectionID)
	if !ok {
		return
	}
	item := model.FindItem(col.Items, n.id)
	if item == nil || item.Request == nil {
		return
	}
	a.copyRequestCURL(&Tab{
		Kind:         requestTabKind,
		CollectionID: n.collectionID,
		Request:      item.Request.Clone(),
	})
}

func (a *App) findCollectionRequestTab(colID, reqID string) *Tab {
	if active := a.Active(); active != nil && active.Kind == requestTabKind && active.CollectionID == colID && active.Request.ID == reqID {
		return active
	}
	for _, tab := range a.tabs {
		if tab.Kind == requestTabKind && tab.CollectionID == colID && tab.Request.ID == reqID {
			return tab
		}
	}
	return nil
}

func (a *App) duplicateCollectionRequest(n collectionNode) {
	col, ok := a.Svc.Collections.Get(n.collectionID)
	if !ok {
		return
	}
	item := model.FindItem(col.Items, n.id)
	if item == nil || item.Request == nil {
		return
	}
	r := item.Request.Clone()
	r.ID, r.Name = storage.NewID(), fmt.Sprintf(a.S.Collections.CopyName, item.Name)
	r, err := a.Svc.Collections.SaveRequest(n.collectionID, n.parentID, r)
	if a.collectionError(err) {
		return
	}
	a.refreshCollections()
	a.OpenRequest(r, n.collectionID)
}

// RequestSave asks where to save t, or saves in place when t already
// belongs to a collection. The request editor's Save button and
// Ctrl/Cmd+S call it.
func (a *App) RequestSave(t *Tab) {
	if t == nil {
		return
	}
	if t.Kind == collectionSettingsTabKind {
		a.saveCollectionSettings(t)
		return
	}
	if col, ok := a.Svc.Collections.Get(t.CollectionID); t.CollectionID != "" && ok {
		found := false
		model.WalkRequests(col.Items, func(r *model.Request) {
			if r.ID == t.Request.ID {
				found = true
			}
		})
		if found {
			r, err := a.Svc.Collections.SaveRequest(t.CollectionID, "", t.Request.Clone())
			if a.collectionError(err) {
				return
			}
			t.Request, t.Dirty = r, false
			a.requestTab(t).saved = true
			a.refreshCollections()
			a.Toast(a.S.Collections.Saved, "", ui.ToastSuccess)
			return
		}
	}
	destination := a.workspaceCollectionID()
	if t.CollectionID == "" && a.collections.selected.collectionID != "" {
		if _, ok := a.Svc.Collections.Get(a.collections.selected.collectionID); ok {
			destination = a.collections.selected.collectionID
		}
	}
	if destination == "" {
		a.Toast(a.S.Common.Error, a.S.Collections.WorkspaceEmpty, ui.ToastError)
		return
	}
	a.refreshCollections()
	s := &a.collections
	s.saveTab, s.saveOpen, s.saveName = t, true, strings.TrimSpace(t.Request.Name)
	if s.saveName == "" {
		s.saveName = strings.TrimSpace(t.Request.URL)
		if u, err := url.Parse(s.saveName); err == nil && u.Host != "" {
			s.saveName = u.Host + u.EscapedPath()
		}
		if s.saveName == "" {
			s.saveName = a.S.Collections.NewRequest
		}
	}
	s.saveCollection, s.saveFolder = destination, ""
	s.saveTree = ui.TreeState{}
	s.saveFoldersClosed = make(map[string]bool)
}

// collectionsDialogs declares the save / new / rename dialogs.
func (a *App) collectionsDialogs(c ui.C) {
	s := &a.collections
	if s.dialogOpen {
		a.collectionEditDialog(c)
	}
	if !s.saveOpen {
		return
	}
	a.refreshCollections()
	ui.Modal(c, &s.saveOpen, a.S.Collections.SaveRequest, func() {
		ui.Column(c).FillWidth().Gap(Space3).Children(func() {
			ui.TextField(c, &s.saveName, a.S.Collections.Name, "").FillWidth()
			ui.Text(c, a.S.Collections.Folder)
			a.saveFolderTree(c)
		})
	}, func() {
		if ui.Button(c, a.S.Collections.Cancel).Outline().Clicked() {
			s.saveOpen = false
		}
		valid := strings.TrimSpace(s.saveName) != ""
		if ui.Button(c, a.S.Collections.Save).Disabled(!valid).Clicked() {
			c.After(a.saveCollectionRequest)
		}
	})
}

func (a *App) openCollectionAuth(n collectionNode) {
	a.openCollectionSettings(n, collectionSettingsAuthentication)
}

func (a *App) saveFolderTree(c ui.C) {
	s, theme := &a.collections, c.Theme()
	hasChildren := make(map[string]bool)
	for _, n := range s.all {
		if n.collectionID == s.saveCollection && n.branch && n.id != "" {
			hasChildren[n.parentID] = true
		}
	}
	s.saveFolders = s.saveFolders[:0]
	hiddenBelow := -1
	for _, n := range s.all {
		if n.collectionID != s.saveCollection || !n.branch {
			continue
		}
		if hiddenBelow >= 0 && n.depth > hiddenBelow {
			continue
		}
		hiddenBelow = -1
		if n.id == "" {
			n.name = a.S.Collections.Root
		}
		s.saveFolders = append(s.saveFolders, n)
		if s.saveFoldersClosed[n.id] {
			hiddenBelow = n.depth
		}
	}
	tree := &s.saveTree
	tree.Key = func(i int) int { return s.saveFolders[i].key }
	tree.Node = func(i int) ui.TreeNode {
		n := s.saveFolders[i]
		return ui.TreeNode{Depth: n.depth, Branch: hasChildren[n.id], Expanded: !s.saveFoldersClosed[n.id], Selected: n.id == s.saveFolder}
	}
	rowHeight := theme.Metrics.ControlHeight
	ui.Tree(c, tree, len(s.saveFolders), func(i int) string { return s.saveFolders[i].name }, func(i int) {
		n := s.saveFolders[i]
		rc := c.KeyInt(n.key)
		ui.Icon(rc, icons.Folder).Size(Space4, Space4).Color(theme.MutedForeground)
		ui.Text(rc, n.name).Grow(1).MinWidth(0).Ellipsis()
	}).Label(a.S.Collections.Folder).FillWidth().Height(float32(min(len(s.saveFolders), 6))*rowHeight).
		Border(1, theme.Border).Radius(theme.Metrics.RadiusControl)
	if i, ok := tree.Toggled(); ok {
		id := s.saveFolders[i].id
		c.After(func() { s.saveFoldersClosed[id] = !s.saveFoldersClosed[id] })
	}
	if i, ok := tree.Chosen(); ok {
		id := s.saveFolders[i].id
		c.After(func() { s.saveFolder = id })
	}
}

func (a *App) saveCollectionRequest() {
	s := &a.collections
	if s.saveTab == nil || strings.TrimSpace(s.saveName) == "" {
		return
	}
	r := s.saveTab.Request.Clone()
	r.Name = strings.TrimSpace(s.saveName)
	r, err := a.Svc.Collections.SaveRequest(s.saveCollection, s.saveFolder, r)
	if a.collectionError(err) {
		a.refreshCollections()
		return
	}
	s.saveTab.Request, s.saveTab.CollectionID, s.saveTab.Dirty = r, s.saveCollection, false
	s.saveOpen = false
	a.requestTab(s.saveTab).saved = true
	a.refreshCollections()
	a.Toast(a.S.Collections.Saved, "", ui.ToastSuccess)
}

func (a *App) collectionNameDialog(dialog collectionDialog, n collectionNode) {
	s := &a.collections
	s.dialogOpen, s.dialog, s.target, s.name = true, dialog, n, ""
	if dialog == collectionRename {
		s.name = n.name
	}
}

func (a *App) collectionEditDialog(c ui.C) {
	s, text := &a.collections, a.S.Collections
	title, action := text.NewFolder, text.Create
	switch s.dialog {
	case collectionRename:
		title, action = text.Rename, text.Rename
	case collectionDelete:
		title, action = text.DeleteTitle, text.Delete
	}
	ui.Modal(c, &s.dialogOpen, title, func() {
		if s.dialog == collectionDelete {
			ui.Text(c, fmt.Sprintf(text.DeletePrompt, s.target.name))
			return
		}
		ui.Text(c, text.Name).FontSize(c.Theme().Metrics.FontSizeS).Muted()
		ui.TextField(c, &s.name, text.Name, text.Name).FillWidth()
	}, func() {
		if ui.Button(c, text.Cancel).Outline().Clicked() {
			s.dialogOpen = false
		}
		if ui.Button(c, action).Disabled(s.dialog != collectionDelete && strings.TrimSpace(s.name) == "").Clicked() {
			c.After(a.applyCollectionEdit)
		}
	})
}

func (a *App) applyCollectionEdit() {
	s := &a.collections
	n, name := s.target, strings.TrimSpace(s.name)
	var err error
	switch s.dialog {
	case collectionFolder:
		if n.collectionID == "" {
			n = collectionNode{collectionID: a.workspaceCollectionID(), branch: true}
			if n.collectionID == "" {
				col, err := a.Svc.Collections.Create(a.S.Collections.WorkspaceDefaultName)
				if a.collectionError(err) {
					return
				}
				n.collectionID = col.ID
			}
			s.target = n
		}
		_, err = a.Svc.Collections.AddFolder(n.collectionID, n.id, name)
		if err == nil {
			s.closed[s.nodeKey(n)] = false
		}
	case collectionRename:
		if n.id == "" {
			if col, ok := a.Svc.Collections.Get(n.collectionID); ok {
				col.Name = name
				err = a.Svc.Collections.Save(col)
			}
		} else {
			err = a.Svc.Collections.RenameItem(n.collectionID, n.id, name)
		}
	case collectionDelete:
		if n.id == "" {
			err = a.Svc.Collections.Delete(n.collectionID)
		} else {
			err = a.Svc.Collections.DeleteItem(n.collectionID, n.id)
		}
	}
	if a.collectionError(err) {
		return
	}
	if s.dialog == collectionRename && n.id != "" && !n.branch {
		// Keep an open editor from undoing the rename on its next save.
		for _, tab := range a.tabs {
			if tab.CollectionID == n.collectionID && tab.Request.ID == n.id {
				tab.Request.Name = name
			}
		}
	}
	s.dialogOpen = false
	a.refreshCollections()
}

func (a *App) exportCollection(id string) {
	col, ok := a.Svc.Collections.Get(id)
	if !ok {
		return
	}
	path, err := app.SaveFile(app.SaveFileOptions{Title: a.S.Collections.Export, SuggestedName: col.Name + ".json", DefaultExtension: "json", Filters: []app.FileFilter{{Name: "JSON", Pattern: "*.json"}}})
	if a.collectionError(err) || path == "" {
		return
	}
	data, err := json.MarshalIndent(col, "", "  ")
	if err == nil {
		err = os.WriteFile(path, append(data, '\n'), 0600)
	}
	if !a.collectionError(err) {
		a.Toast(a.S.Collections.Exported, "", ui.ToastSuccess)
	}
}
