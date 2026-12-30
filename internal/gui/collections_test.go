package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

// A direct application mutation has no native input event to request a paint.
func collectionsPaint(h *harness) {
	h.t.Helper()
	if err := h.D.Resize(1280, 800); err != nil {
		h.t.Fatal(err)
	}
}

func collectionsTreeHasItem(h *harness, itemID string) bool {
	for _, node := range h.App.collections.visible {
		if node.id == itemID {
			return true
		}
	}
	return false
}

func collectionsOption(h *harness, name string) {
	h.t.Helper()
	var selected *gfx.Hit
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == name && !hit.Container && (selected == nil || hit.Layer >= selected.Layer) {
			hit := hit
			selected = &hit
		}
	}
	if selected == nil {
		h.t.Fatalf("option %q missing", name)
	}
	b := selected.Bounds
	if err := h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
		h.t.Fatal(err)
	}
}

func collectionsReplace(h *harness, name, value string) {
	h.t.Helper()
	envClickField(h, name)
	if err := h.D.Key(gfx.KeyHome, 0); err != nil {
		h.t.Fatal(err)
	}
	if err := h.D.Key(gfx.KeyEnd, gfx.ModifierShift); err != nil {
		h.t.Fatal(err)
	}
	if err := h.D.Type(value); err != nil {
		h.t.Fatal(err)
	}
}

func collectionsContext(h *harness, name, action string) {
	h.t.Helper()
	collectionsOpenContext(h, name)
	collectionsOption(h, action)
	h.pump()
}

func collectionsOpenContext(h *harness, name string) {
	h.t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label != name || hit.Expandable {
			continue
		}
		b := hit.Bounds
		if err := h.D.ClickButton(b.X+b.Width/2, b.Y+b.Height/2, gfx.PointerButtonSecondary); err != nil {
			h.t.Fatal(err)
		}
		return
	}
	h.t.Fatalf("no collection row %q; have %q", name, h.hitLabels())
}

func TestCollectionsFolderContextHidesSpecializedRequests(t *testing.T) {
	h := newHarness(t)
	col := collectionsCreate(h, "API")
	if _, err := h.Svc.Collections.AddFolder(col.ID, "", "Services"); err != nil {
		t.Fatal(err)
	}
	collectionsPaint(h)
	collectionsOpenContext(h, "Services")
	labels := h.App.S.Collections
	for _, label := range []string{labels.NewRequest} {
		if !h.shows(label) {
			t.Errorf("folder menu is missing %q", label)
		}
	}
	for _, label := range []string{labels.NewWebSocket, labels.NewGraphQL, h.App.S.GRPC.NewRequest, h.App.S.SOAP.NewRequest, h.App.S.SOAP.New12Request, labels.Authentication, labels.Variables, labels.Export} {
		if h.shows(label) {
			t.Errorf("folder menu unexpectedly shows %q", label)
		}
	}
}

func collectionsCreate(h *harness, name string) model.Collection {
	h.t.Helper()
	_, err := h.Svc.Collections.Create(name)
	authMust(h.t, err)
	collectionsPaint(h)
	for _, col := range h.Svc.Collections.List() {
		if col.Name == name {
			return col
		}
	}
	h.t.Fatalf("collection %q was not stored", name)
	return model.Collection{}
}

func TestCollectionsAddFolderWithoutTreeSelection(t *testing.T) {
	for _, hasCollection := range []bool{true, false} {
		name := "empty workspace"
		if hasCollection {
			name = "existing workspace"
		}
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			var collectionID string
			if hasCollection {
				collectionID = collectionsCreate(h, "Payments").ID
			}
			labels := h.App.S.Collections
			h.click(labels.Add)
			collectionsOption(h, labels.NewFolder)
			h.typeInto(labels.Name, "555")
			h.click(labels.Create)
			cols := h.Svc.Collections.List()
			if len(cols) != 1 || len(cols[0].Items) != 1 || cols[0].Items[0].Name != "555" || cols[0].Items[0].Type != model.ItemFolder {
				t.Fatal("folder was not created at the workspace root")
			}
			if hasCollection && cols[0].ID != collectionID {
				t.Fatal("creating the folder replaced the existing workspace")
			}
		})
	}
}

func TestCollectionsCreateCollectionAndNestedFolder(t *testing.T) {
	h := newHarness(t)
	if !workspaceSidebarShows(h, h.App.S.Collections.WorkspaceEmpty) {
		t.Fatal("missing empty state")
	}
	col := collectionsCreate(h, "Payments")
	if !h.shows("Payments") || workspaceSidebarShows(h, h.App.S.Collections.WorkspaceEmpty) {
		t.Fatal("tree did not replace empty state")
	}
	collectionsContext(h, "Payments", h.App.S.Collections.NewFolder)
	h.typeInto(h.App.S.Collections.Name, "Invoices")
	h.click(h.App.S.Collections.Create)
	h.pump()
	collectionsContext(h, "Invoices", h.App.S.Collections.NewFolder)
	h.typeInto(h.App.S.Collections.Name, "Archived")
	h.click(h.App.S.Collections.Create)
	h.pump()
	stored, _ := h.Svc.Collections.Get(col.ID)
	if len(stored.Items) != 1 || stored.Items[0].Name != "Invoices" || len(stored.Items[0].Items) != 1 || stored.Items[0].Items[0].Name != "Archived" {
		t.Fatalf("wrong hierarchy: %+v", stored.Items)
	}
	if !h.shows("Archived") {
		t.Fatal("nested folder missing from tree")
	}
}

func TestCollectionsSaveRequestAndSaveAgainInPlace(t *testing.T) {
	h := newHarness(t)
	col := collectionsCreate(h, "Payments")
	collectionsContext(h, "Payments", h.App.S.Collections.NewFolder)
	h.typeInto(h.App.S.Collections.Name, "Invoices")
	h.click(h.App.S.Collections.Create)
	h.pump()
	parent, _ := h.Svc.Collections.Get(col.ID)
	child, err := h.Svc.Collections.AddFolder(col.ID, parent.Items[0].ID, "Archived")
	authMust(t, err)
	tab := h.App.Active()
	tab.Request.URL, tab.Dirty = "https://example.test/invoices?limit=10", true
	h.App.RequestSave(tab)
	collectionsPaint(h)
	if !h.App.collections.saveOpen || h.App.collections.saveName != "example.test/invoices" {
		t.Fatal("save did not open with URL-derived name")
	}
	collectionsReplace(h, h.App.S.Collections.Name, "List invoices")
	disclosure := h.App.collections.saveTree.DisclosureID(1)
	for _, visible := range []bool{false, true} {
		found := false
		for _, hit := range h.D.Snapshot().Hits {
			if hit.ID == disclosure {
				b := hit.Bounds
				authMust(t, h.D.Click(b.X+b.Width/2, b.Y+b.Height/2))
				found = true
				break
			}
		}
		childVisible := false
		for _, row := range h.App.collections.saveFolders {
			childVisible = childVisible || row.id == child.ID
		}
		if !found || childVisible != visible {
			t.Fatalf("nested folder visibility after toggling = %v, want %v", childVisible, visible)
		}
	}
	collectionsOption(h, "Archived")
	if h.App.collections.saveFolder != child.ID {
		t.Fatal("nested folder was not selected")
	}
	collectionsOption(h, h.App.S.Collections.Save)
	h.pump()
	stored, _ := h.Svc.Collections.Get(col.ID)
	if tab.CollectionID != col.ID || tab.Request.Name != "List invoices" || tab.Dirty || h.App.collections.saveOpen {
		t.Fatalf("tab was not saved: %+v", tab)
	}
	if len(stored.Items[0].Items[0].Items) != 1 || stored.Items[0].Items[0].Items[0].Request.URL != tab.Request.URL {
		t.Fatal("request not saved inside selected folder")
	}
	tab.Request.URL, tab.Dirty = "https://example.test/invoices?limit=20", true
	h.App.RequestSave(tab)
	collectionsPaint(h)
	stored, _ = h.Svc.Collections.Get(col.ID)
	if h.App.collections.saveOpen || tab.Dirty || len(stored.Items) != 1 || len(stored.Items[0].Items[0].Items) != 1 || stored.Items[0].Items[0].Items[0].Request.URL != tab.Request.URL {
		t.Fatal("second save did not update the same nested request")
	}
	if !h.shows(h.App.S.Collections.Saved) {
		t.Fatal("success toast missing")
	}
}

func TestCollectionsSaveNeedsOnlyNameAtNamespaceRoot(t *testing.T) {
	h := newHarness(t)
	tab := h.App.Active()
	tab.Dirty = true
	h.App.RequestSave(tab)
	collectionsPaint(h)
	if h.App.collections.saveOpen || !tab.Dirty || len(h.Svc.Collections.List()) != 0 || !h.shows(h.App.S.Collections.WorkspaceEmpty) {
		t.Fatal("saving without a namespace should keep the draft and explain how to proceed")
	}
	col := collectionsCreate(h, "Monitoring")
	h.App.RequestSave(tab)
	collectionsPaint(h)
	collectionsReplace(h, h.App.S.Collections.Name, "Health check")
	collectionsOption(h, h.App.S.Collections.Save)
	h.pump()
	stored, _ := h.Svc.Collections.Get(col.ID)
	if len(stored.Items) != 1 || stored.Items[0].Name != "Health check" || tab.CollectionID != col.ID || tab.Dirty {
		t.Fatalf("root save failed: %+v", stored.Items)
	}
}

func TestCollectionsTreeUsesCompactContiguousRows(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, mode := range []string{"light", "dark"} {
			for _, font := range []string{"small", "medium", "large"} {
				t.Run(lang+"/"+mode+"/"+font, func(t *testing.T) {
					svc := fake.New()
					col, err := svc.Collections.Create("Collection")
					authMust(t, err)
					folder, err := svc.Collections.AddFolder(col.ID, "", "Folder")
					authMust(t, err)
					for _, name := range []string{"First", "Second"} {
						r := model.NewRequest(name)
						r.Name = name
						_, err := svc.Collections.SaveRequest(col.ID, folder.ID, r)
						authMust(t, err)
					}
					h := newHarness(t, svc)
					settings := svc.Settings.Get()
					settings.Language, settings.Theme, settings.FontSize = lang, mode, font
					h.App.ApplySettings(settings)
					requestRepaint(h)
					lastBottom := float32(0)
					for i := range h.App.collections.visible {
						found := false
						for _, hit := range h.D.Snapshot().Hits {
							if hit.ID != h.App.collections.tree.RowID(i) {
								continue
							}
							if hit.Bounds.Height != 24 || i > 0 && hit.Bounds.Y != lastBottom {
								t.Fatalf("row %d is not compact and contiguous: %+v after %g", i, hit.Bounds, lastBottom)
							}
							lastBottom = hit.Bounds.Y + hit.Bounds.Height
							found = true
							break
						}
						if !found {
							t.Fatalf("row %d has no accessible hit", i)
						}
						name := h.App.collections.visible[i].name
						labelFound := false
						for _, label := range h.D.Snapshot().Labels {
							if label.Value == name {
								labelFound = true
								// Names follow the caption step of the chosen font size, and stay
								// inside the compact row.
								if want := h.App.theme.Metrics.FontSizeS; label.FontSize != want || label.Bounds.Height > 24 {
									t.Fatalf("tree label %s is not compact: want size %g, got %+v", name, want, label)
								}
							}
						}
						if !labelFound {
							t.Fatalf("row %d has no name", i)
						}
					}
				})
			}
		}
	}
}

func TestCollectionsTreeOpensRequestAndTogglesFolders(t *testing.T) {
	svc := fake.New()
	col, _ := svc.Collections.Create("Payments")
	folder, _ := svc.Collections.AddFolder(col.ID, "", "Invoices")
	r := model.NewRequest("list-invoices")
	r.Name, r.URL, r.Method = "List invoices", "https://example.test/invoices", model.MethodPost
	_, _ = svc.Collections.SaveRequest(col.ID, folder.ID, r)
	h := newHarness(t, svc)
	if !h.shows("POST") {
		t.Fatal("method badge missing")
	}
	h.click("List invoices")
	h.pump()
	if h.App.Active().Request.ID != r.ID || h.App.Active().CollectionID != col.ID || len(h.App.Tabs()) != 1 {
		t.Fatal("choosing tree request did not open it in active tab")
	}
	for i, n := range h.App.collections.visible {
		if n.id != folder.ID {
			continue
		}
		id := h.App.collections.tree.DisclosureID(i)
		for _, hit := range h.D.Snapshot().Hits {
			if hit.ID != id {
				continue
			}
			b := hit.Bounds
			if err := h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			h.pump()
			if collectionsTreeHasItem(h, r.ID) {
				t.Fatal("collapsed folder still shows request")
			}
			if err := h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			h.pump()
			if !collectionsTreeHasItem(h, r.ID) {
				t.Fatal("expanded folder did not restore request")
			}
			return
		}
	}
	t.Fatal("folder disclosure missing")
}

func TestCollectionsFolderClickExpandsOnlyOneLevel(t *testing.T) {
	for _, target := range []string{"name", "icon", "row", "arrow"} {
		t.Run(target, func(t *testing.T) {
			svc := fake.New()
			col, err := svc.Collections.Create("Tree")
			authMust(t, err)
			parent, err := svc.Collections.AddFolder(col.ID, "", "Parent")
			authMust(t, err)
			child, err := svc.Collections.AddFolder(col.ID, parent.ID, "Child")
			authMust(t, err)
			grandchild, err := svc.Collections.AddFolder(col.ID, child.ID, "Grandchild")
			authMust(t, err)
			sibling, err := svc.Collections.AddFolder(col.ID, "", "Sibling")
			authMust(t, err)
			direct := model.NewRequest("direct")
			direct.Name = "Direct request"
			_, err = svc.Collections.SaveRequest(col.ID, parent.ID, direct)
			authMust(t, err)
			nested := model.NewRequest("nested")
			nested.Name = "Nested request"
			_, err = svc.Collections.SaveRequest(col.ID, grandchild.ID, nested)
			authMust(t, err)
			h := newHarness(t, svc)
			tab := h.App.Active()
			click := func(id string) {
				t.Helper()
				for i, node := range h.App.collections.visible {
					if node.id != id {
						continue
					}
					hitID := h.App.collections.tree.RowID(i)
					if target == "arrow" {
						hitID = h.App.collections.tree.DisclosureID(i)
					}
					for _, hit := range h.D.Snapshot().Hits {
						if hit.ID != hitID {
							continue
						}
						b := hit.Bounds
						x := b.X + b.Width/2
						switch target {
						case "icon":
							x = b.X + compactIconSize/2
						case "row":
							x = b.X + b.Width - Space6
						case "name":
							for _, label := range h.D.Snapshot().Labels {
								if label.Value == node.name {
									x = label.Bounds.X + label.Bounds.Width/2
									break
								}
							}
						}
						authMust(t, h.D.Click(x, b.Y+b.Height/2))
						h.pump()
						return
					}
				}
				t.Fatalf("folder %q is not clickable", id)
			}
			click("")
			if len(h.App.collections.visible) != 1 {
				t.Fatal("clicking root did not collapse it")
			}
			click("")
			if !collectionsTreeHasItem(h, parent.ID) || !collectionsTreeHasItem(h, sibling.ID) || collectionsTreeHasItem(h, child.ID) || collectionsTreeHasItem(h, direct.ID) {
				t.Fatal("root did not expand only one level")
			}
			click(sibling.ID)
			click(parent.ID)
			if !collectionsTreeHasItem(h, child.ID) || !collectionsTreeHasItem(h, direct.ID) || collectionsTreeHasItem(h, grandchild.ID) || h.App.collections.closed[col.ID+"/"+sibling.ID] {
				t.Fatal("parent expanded descendants or changed a sibling")
			}
			click(child.ID)
			if !collectionsTreeHasItem(h, grandchild.ID) || collectionsTreeHasItem(h, nested.ID) {
				t.Fatal("child did not expand only one level")
			}
			click(grandchild.ID)
			if !collectionsTreeHasItem(h, nested.ID) {
				t.Fatal("grandchild did not show its request")
			}
			click(parent.ID)
			click(parent.ID)
			if !collectionsTreeHasItem(h, child.ID) || collectionsTreeHasItem(h, grandchild.ID) || collectionsTreeHasItem(h, nested.ID) {
				t.Fatal("reopening parent also reopened descendants")
			}
			if h.App.Active() != tab || len(h.App.Tabs()) != 1 {
				t.Fatal("folder clicks changed the active request tab")
			}
			h.click(direct.Name)
			if h.App.Active().Request.ID != direct.ID {
				t.Fatal("request clicks no longer open requests")
			}
		})
	}
}

func TestCollectionsRenameAndDeleteTreeNodes(t *testing.T) {
	h := newHarness(t)
	col := collectionsCreate(h, "Payments")
	collectionsContext(h, "Payments", h.App.S.Collections.NewFolder)
	h.typeInto(h.App.S.Collections.Name, "Invoices")
	h.click(h.App.S.Collections.Create)
	h.pump()
	collectionsContext(h, "Invoices", h.App.S.Collections.Rename)
	collectionsReplace(h, h.App.S.Collections.Name, "Receipts")
	h.click(h.App.S.Collections.Rename)
	h.pump()
	if h.shows("Invoices") || !h.shows("Receipts") {
		t.Fatal("renamed folder not reflected in tree")
	}
	collectionsContext(h, "Receipts", h.App.S.Collections.Delete)
	if !h.shows(h.App.S.Collections.DeleteTitle) {
		t.Fatal("delete confirmation missing")
	}
	stored, _ := h.Svc.Collections.Get(col.ID)
	if len(stored.Items) != 1 {
		t.Fatal("deleted before confirmation")
	}
	h.click(h.App.S.Collections.Cancel)
	h.pump()
	if !h.shows("Receipts") {
		t.Fatal("cancelled deletion removed folder")
	}
	collectionsContext(h, "Receipts", h.App.S.Collections.Delete)
	h.click(h.App.S.Collections.Delete)
	h.pump()
	stored, _ = h.Svc.Collections.Get(col.ID)
	if len(stored.Items) != 0 || h.shows("Receipts") {
		t.Fatal("confirmed deletion did not update tree")
	}
	collectionsContext(h, "Payments", h.App.S.Collections.Rename)
	collectionsReplace(h, h.App.S.Collections.Name, "Billing")
	h.click(h.App.S.Collections.Rename)
	h.pump()
	if !h.shows("Billing") || h.shows("Payments") {
		t.Fatal("collection rename not reflected in tree")
	}
	collectionsContext(h, "Billing", h.App.S.Collections.Delete)
	h.click(h.App.S.Collections.Delete)
	h.pump()
	if len(h.Svc.Collections.List()) != 0 || !workspaceSidebarShows(h, h.App.S.Collections.WorkspaceEmpty) {
		t.Fatal("deleted collection still shown")
	}
}

func TestCollectionsNewRequestDuplicateRenameAndDelete(t *testing.T) {
	h := newHarness(t)
	col := collectionsCreate(h, "Payments")
	collectionsContext(h, "Payments", h.App.S.Collections.NewRequest)
	r := h.App.Active().Request
	if r.ID == "" || r.Method != model.MethodGet || h.App.Active().CollectionID != col.ID {
		t.Fatal("new request was not saved and opened")
	}
	collectionsContext(h, r.Name, h.App.S.Collections.Rename)
	collectionsReplace(h, h.App.S.Collections.Name, "Get payment")
	h.click(h.App.S.Collections.Rename)
	h.pump()
	if h.App.Active().Request.Name != "Get payment" {
		t.Fatal("open editor retained the old request name")
	}
	collectionsContext(h, "Get payment", h.App.S.Collections.Duplicate)
	copyName := fmt.Sprintf(h.App.S.Collections.CopyName, "Get payment")
	copy := h.App.Active().Request
	if copy.ID == r.ID || copy.Name != copyName || !collectionsTreeHasItem(h, copy.ID) {
		t.Fatal("duplicate was not stored with a new ID")
	}
	stored, _ := h.Svc.Collections.Get(col.ID)
	if len(stored.Items) != 2 {
		t.Fatal("duplicate replaced the original")
	}
	collectionsContext(h, copyName, h.App.S.Collections.Delete)
	h.click(h.App.S.Collections.Delete)
	h.pump()
	if collectionsTreeHasItem(h, copy.ID) || !collectionsTreeHasItem(h, r.ID) {
		t.Fatal("request deletion affected wrong row")
	}
}

func TestCollectionsContextCopyAsCURL(t *testing.T) {
	h := newHarness(t)
	col := collectionsCreate(h, "API")
	col.Variables = []model.KV{{Key: "baseUrl", Value: "https://api.example.test"}}
	if err := h.Svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	httpReq := model.NewRequest("req-http")
	httpReq.Name = "Health"
	httpReq.Method = model.MethodGet
	httpReq.URL = "{{baseUrl}}/health"
	if _, err := h.Svc.Collections.SaveRequest(col.ID, "", httpReq); err != nil {
		t.Fatal(err)
	}
	wsReq := model.NewRequest("req-ws")
	wsReq.Name = "Socket"
	wsReq.Method = webSocketMethod
	wsReq.URL = "wss://api.example.test/ws"
	if _, err := h.Svc.Collections.SaveRequest(col.ID, "", wsReq); err != nil {
		t.Fatal(err)
	}
	grpcReq := model.NewRequest("req-grpc")
	grpcReq.Name = "Unary"
	grpcReq.Method = model.MethodGRPC
	grpcReq.URL = "grpc://api.example.test/pkg.Svc/Call"
	if _, err := h.Svc.Collections.SaveRequest(col.ID, "", grpcReq); err != nil {
		t.Fatal(err)
	}
	collectionsPaint(h)

	// Unopened HTTP request copies resolved cURL from saved collection data.
	collectionsContext(h, "Health", h.App.S.Request.CopyCURL)
	if got := h.D.Clipboard(); !strings.Contains(got, "curl -X 'GET'") || !strings.Contains(got, "'https://api.example.test/health'") {
		t.Fatalf("unopened request cURL = %q", got)
	}

	// Open HTTP request with unsaved edits copies the live tab draft.
	collectionsContext(h, "Health", h.App.S.Collections.Open)
	h.App.Active().Request.URL = "{{baseUrl}}/ready"
	collectionsPaint(h)
	collectionsContext(h, "Health", h.App.S.Request.CopyCURL)
	if got := h.D.Clipboard(); !strings.Contains(got, "'https://api.example.test/ready'") {
		t.Fatalf("open request cURL = %q", got)
	}

	// WebSocket and gRPC requests do not show Copy as cURL in context menu.
	for _, name := range []string{"Socket", "Unary"} {
		for _, hit := range h.D.Snapshot().Hits {
			if hit.Label != name || hit.Expandable {
				continue
			}
			b := hit.Bounds
			if err := h.D.ClickButton(b.X+b.Width/2, b.Y+b.Height/2, gfx.PointerButtonSecondary); err != nil {
				t.Fatal(err)
			}
			h.pump()
			if h.shows(h.App.S.Request.CopyCURL) {
				t.Fatalf("%s request should not show Copy as cURL", name)
			}
			if err := h.D.Key(gfx.KeyEscape, 0); err != nil {
				t.Fatal(err)
			}
			h.pump()
			break
		}
	}
}

func TestCollectionsSavingDeletedRequestOpensDialog(t *testing.T) {
	h := newHarness(t)
	col := collectionsCreate(h, "Payments")
	collectionsContext(h, "Payments", h.App.S.Collections.NewRequest)
	tab := h.App.Active()
	if err := h.Svc.Collections.DeleteItem(col.ID, tab.Request.ID); err != nil {
		t.Fatal(err)
	}
	tab.Dirty = true
	h.App.RequestSave(tab)
	collectionsPaint(h)
	if !h.App.collections.saveOpen || !tab.Dirty {
		t.Fatal("deleted request should ask where to save")
	}
}

type collectionsFailing struct {
	service.CollectionService
	fail bool
}

func (s *collectionsFailing) SaveRequest(colID, parentID string, r model.Request) (model.Request, error) {
	if s.fail {
		return r, errors.New("disk unavailable")
	}
	return s.CollectionService.SaveRequest(colID, parentID, r)
}

func TestCollectionsSaveErrorRetainsDialogAndDirtyRequest(t *testing.T) {
	svc := fake.New()
	_, err := svc.Collections.Create("Payments")
	authMust(t, err)
	failing := &collectionsFailing{CollectionService: svc.Collections, fail: true}
	svc.Collections = failing
	h := newHarness(t, svc)
	tab := h.App.Active()
	tab.Dirty = true
	h.App.RequestSave(tab)
	collectionsPaint(h)
	collectionsOption(h, h.App.S.Collections.Save)
	h.pump()
	if !h.App.collections.saveOpen || !tab.Dirty || tab.CollectionID != "" || !h.shows(h.App.S.Common.Error) || !h.shows("disk unavailable") {
		t.Fatal("failed save lost edits or did not report error")
	}
	failing.fail = false
	collectionsOption(h, h.App.S.Collections.Save)
	h.pump()
	if len(h.Svc.Collections.List()) != 1 || h.App.collections.saveOpen || tab.Dirty {
		t.Fatal("retry failed or created an extra collection")
	}
	tab.Dirty = true
	failing.fail = true
	h.App.RequestSave(tab)
	collectionsPaint(h)
	if !tab.Dirty || h.App.collections.saveOpen {
		t.Fatal("failed in-place save lost dirty state")
	}
}

func TestCollectionsExternalChangesRefreshTree(t *testing.T) {
	h := newHarness(t)
	col, _ := h.Svc.Collections.Create("Imported")
	r := model.NewRequest("imported")
	r.Name = "Imported request"
	_, _ = h.Svc.Collections.SaveRequest(col.ID, "", r)
	collectionsPaint(h)
	if !h.shows("Imported request") {
		t.Fatal("external collection change not shown")
	}
	r.URL = "https://example.test/latest"
	_, _ = h.Svc.Collections.SaveRequest(col.ID, "", r)
	collectionsPaint(h)
	h.click("Imported request")
	if h.App.Active().Request.URL != r.URL {
		t.Fatal("tree opened stale request contents")
	}
}

func BenchmarkCollectionsPanePaint(b *testing.B) {
	svc := fake.New()
	col, _ := svc.Collections.Create("Payments")
	for i := range 20 {
		r := model.NewRequest(fmt.Sprintf("request-%d", i))
		r.Name = fmt.Sprintf("Request %d", i)
		_, _ = svc.Collections.SaveRequest(col.ID, "", r)
	}
	a := New(svc)
	page := ui.NewPage(ui.PageConfig{View: a.collectionsPane, Theme: &a.theme})
	d, err := app.NewDriver(ui.Configure(page, app.Config{Width: 260, Height: 700}), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer d.Close()
	for range 5 {
		if err := d.Pump(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := d.Resize(260, 700); err != nil {
			b.Fatal(err)
		}
	}
}

func collectionsRowHit(h *harness, name string) gfx.Hit {
	h.t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == name && !hit.Expandable && !hit.Container {
			return hit
		}
	}
	h.t.Fatalf("missing row %q; have %q", name, h.hitLabels())
	return gfx.Hit{}
}

func collectionsDrag(h *harness, from, to string) {
	h.t.Helper()
	collectionsDragAt(h, from, to, 0.5)
}

func collectionsDragAt(h *harness, from, to string, fraction float32) {
	h.t.Helper()
	source, target := collectionsRowHit(h, from).Bounds, collectionsRowHit(h, to).Bounds
	x, y := source.X+source.Width/3, source.Y+source.Height/2
	tx, ty := target.X+target.Width/3, target.Y+target.Height*fraction
	if err := h.D.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		h.t.Fatal(err)
	}
	for _, step := range []float32{0.5, 1} {
		if err := h.D.Move(x+(tx-x)*step, y+(ty-y)*step); err != nil {
			h.t.Fatal(err)
		}
	}
	if err := h.D.Release(tx, ty, gfx.PointerButtonPrimary); err != nil {
		h.t.Fatal(err)
	}
	h.pump()
}

func TestCollectionsDragFeedback(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, drop := range []struct {
			name     string
			target   string
			fraction float32
			where    ui.TreeDrop
		}{
			{"inside", "Target", 0.5, ui.TreeDropInside},
			{"before", "Anchor", 0.1, ui.TreeDropBefore},
			{"after", "Anchor", 0.9, ui.TreeDropAfter},
		} {
			t.Run(mode+"/"+drop.name, func(t *testing.T) {
				svc := fake.New()
				settings := model.DefaultSettings()
				settings.Theme = mode
				authMust(t, svc.Settings.Save(settings))
				col, err := svc.Collections.Create("API")
				authMust(t, err)
				source, err := svc.Collections.AddFolder(col.ID, "", "Source")
				authMust(t, err)
				target, err := svc.Collections.AddFolder(col.ID, "", "Target")
				authMust(t, err)
				moved := collectionsAddRequest(t, svc, col.ID, source.ID, "Moved", model.MethodGet)
				collectionsAddRequest(t, svc, col.ID, target.ID, "Anchor", model.MethodPost)
				h := newHarness(t, svc)
				collectionsPaint(h)
				before := collectionText(t, h, drop.target).Bounds
				from, to := collectionsRowHit(h, "Moved").Bounds, collectionsRowHit(h, drop.target).Bounds
				x, y := from.X+from.Width/3, from.Y+from.Height/2
				tx, ty := to.X+to.Width/3, to.Y+to.Height*drop.fraction
				authMust(t, h.D.Press(x, y, gfx.PointerButtonPrimary))
				authMust(t, h.D.Move(tx, ty))
				h.pump()
				h.pump()
				drag := h.App.collections.tree.DragPtr()
				if !drag.GetValid() || drag.GetTarget().Where != drop.where {
					t.Fatalf("drop feedback = %+v, valid %t", drag.GetTarget(), drag.GetValid())
				}
				if after := collectionText(t, h, drop.target).Bounds; before != after {
					t.Fatalf("drag feedback shifted target label: %v -> %v", before, after)
				}
				edge, focus := h.App.theme.Primary, h.App.theme.Ring
				edge.Alpha *= 0.5
				focus.Alpha *= 0.5
				wash, primary := h.App.theme.Primary.WithAlpha(0.10), h.App.theme.Primary
				marker, background := false, false
				for _, p := range h.D.Snapshot().Primitives {
					if p.Layer != 0 || p.Bounds.Y < to.Y-Space1 || p.Bounds.Bottom() > to.Bottom()+Space1 {
						continue
					}
					if p.Color == edge || p.Color == focus {
						t.Fatal("drag target retained an overlapping outline")
					}
					if p.Kind == app.RectanglePrimitive && p.Color == wash {
						background = true
						if p.Bounds.Y <= to.Y || p.Bounds.Bottom() >= to.Bottom() {
							t.Fatal("drop background touches adjacent rows")
						}
					}
					if p.Kind == app.RectanglePrimitive && p.Color == primary {
						if drop.where == ui.TreeDropInside && p.Bounds.Width == Space1/2 {
							marker = true
							if p.Bounds.Right() >= before.X {
								t.Fatal("drop marker overlaps folder name")
							}
						}
						if drop.where != ui.TreeDropInside && p.Bounds.Height == 2 {
							marker = true
						}
					}
				}
				if !marker || background != (drop.where == ui.TreeDropInside) {
					t.Fatalf("drop marker %t, background %t", marker, background)
				}
				for _, label := range h.D.Snapshot().Labels {
					if label.Layer != 0 {
						t.Fatalf("tooltip covers drag destination: %q", label.Value)
					}
				}
				authMust(t, h.D.Release(tx, ty, gfx.PointerButtonPrimary))
				h.pump()
				stored, _ := svc.Collections.Get(col.ID)
				if model.FindItem(model.FindItem(stored.Items, target.ID).Items, moved.ID) == nil {
					t.Fatal("restyled drag did not move the request")
				}
				if h.App.collections.tree.Dragging() {
					t.Fatal("drag state survived release")
				}
			})
		}
	}
}

func TestCollectionsFoldersFirstAndDragReorder(t *testing.T) {
	svc := fake.New()
	col, err := svc.Collections.Create("API")
	authMust(t, err)
	col.Items = []model.Item{
		{ID: "request", Name: "Health", Type: model.ItemRequest},
		{ID: "first", Name: "First", Type: model.ItemFolder},
		{ID: "second", Name: "Second", Type: model.ItemFolder},
	}
	authMust(t, svc.Collections.Save(col))
	h := newHarness(t, svc)
	if collectionsRowHit(h, "Second").Bounds.Y >= collectionsRowHit(h, "Health").Bounds.Y {
		t.Fatal("folders did not appear before requests")
	}
	collectionsDragAt(h, "Second", "First", 0.1)
	stored, _ := svc.Collections.Get(col.ID)
	if stored.Items[1].ID != "second" || stored.Items[2].ID != "first" {
		t.Fatalf("folder drag did not persist: %+v", stored.Items)
	}
	collectionsDrag(h, "First", "Second")
	stored, _ = svc.Collections.Get(col.ID)
	parent := model.FindItem(stored.Items, "second")
	if len(parent.Items) != 1 || parent.Items[0].ID != "first" {
		t.Fatal("dropping onto a folder did not move the dragged folder inside")
	}
}

// collectionText is the painted run of a tree label or method badge, so the
// columns are checked on the drawing rather than on the widths that produced them.
func collectionText(t *testing.T, h *harness, value string) gfx.Text {
	t.Helper()
	for _, text := range h.D.Snapshot().Texts {
		if text.Value == value {
			return text
		}
	}
	t.Fatalf("tree did not paint %q", value)
	return gfx.Text{}
}

func collectionTextX(t *testing.T, h *harness, name string) float32 {
	t.Helper()
	return collectionText(t, h, name).Bounds.X
}

func collectionsAddRequest(t *testing.T, svc service.Services, colID, folderID, name string, method model.Method) model.Request {
	t.Helper()
	r := model.NewRequest(name)
	r.Name, r.Method = name, method
	r, err := svc.Collections.SaveRequest(colID, folderID, r)
	authMust(t, err)
	return r
}

// TestCollectionsTreeKeepsRowsTight keeps every folder name one gap from its own
// icon, starts each child request badge directly under its parent folder icon,
// and lines the requests of a depth on one name column, so a long method never
// pushes a folder away from its icon.
func TestCollectionsTreeKeepsRowsTight(t *testing.T) {
	svc := fake.New()
	col, err := svc.Collections.Create("API")
	authMust(t, err)
	folder, err := svc.Collections.AddFolder(col.ID, "", "Invoices")
	authMust(t, err)
	_, err = svc.Collections.AddFolder(col.ID, "", "Receipts")
	authMust(t, err)
	nested, err := svc.Collections.AddFolder(col.ID, folder.ID, "Archives")
	authMust(t, err)
	collectionsAddRequest(t, svc, col.ID, "", "Top", model.MethodDelete)
	collectionsAddRequest(t, svc, col.ID, folder.ID, "Wide", model.MethodOptions)
	collectionsAddRequest(t, svc, col.ID, folder.ID, "Plain", model.MethodGet)
	collectionsAddRequest(t, svc, col.ID, nested.ID, "Deep", model.MethodPut)
	h := newHarness(t, svc)
	collectionsPaint(h)
	h.waitFor("tree", func() bool { return len(h.App.collections.visible) >= 7 })

	collection, top := collectionTextX(t, h, "API"), collectionTextX(t, h, "Invoices")
	if step := top - collection; step != collectionIndent {
		t.Fatalf("collection to folder name step = %v, want the %v indent", step, collectionIndent)
	}
	if other := collectionTextX(t, h, "Receipts"); other != top {
		t.Fatalf("sibling folders name at %v and %v", top, other)
	}
	nestedX := collectionTextX(t, h, "Archives")
	if step := nestedX - top; step != collectionIndent {
		t.Fatalf("nested folder name step = %v, want the %v indent", step, collectionIndent)
	}
	// Child requests start directly under their parent folder's icon: a parent's
	// name sits one icon column past where its child's badge text begins.
	if badge := collectionText(t, h, "DELETE").Bounds.X; collection-badge != compactIconSize {
		t.Fatalf("root folder name sits %v past its child badge, want the %v icon", collection-badge, compactIconSize)
	}
	if badge := collectionText(t, h, "GET").Bounds.X; top-badge != compactIconSize {
		t.Fatalf("folder name sits %v past its child badge, want the %v icon", top-badge, compactIconSize)
	}
	// Requests of one depth share a name column, so a GET and an OPTIONS beside
	// each other still start their names together.
	if plain, wide := collectionTextX(t, h, "Plain"), collectionTextX(t, h, "Wide"); plain != wide {
		t.Fatalf("requests of one depth name at %v and %v", plain, wide)
	}
	if deep := collectionTextX(t, h, "Deep"); deep <= nestedX {
		t.Fatalf("deeper request name at %v did not clear its folder at %v", deep, nestedX)
	}
}

// TestCollectionsDragRequestBesideAnotherFoldersRequest moves a request into a
// different folder at the row it was dropped on, which the same-parent-only rule
// used to refuse outright.
func TestCollectionsDragRequestBesideAnotherFoldersRequest(t *testing.T) {
	svc := fake.New()
	col, err := svc.Collections.Create("Payments")
	authMust(t, err)
	source, err := svc.Collections.AddFolder(col.ID, "", "Invoices")
	authMust(t, err)
	target, err := svc.Collections.AddFolder(col.ID, "", "Receipts")
	authMust(t, err)
	moved := collectionsAddRequest(t, svc, col.ID, source.ID, "Moved", model.MethodGet)
	first := collectionsAddRequest(t, svc, col.ID, target.ID, "First", model.MethodGet)
	second := collectionsAddRequest(t, svc, col.ID, target.ID, "Second", model.MethodGet)
	h := newHarness(t, svc)
	collectionsPaint(h)
	collectionsDragAt(h, "Moved", "Second", 0.9)
	stored, _ := svc.Collections.Get(col.ID)
	children := model.FindItem(stored.Items, target.ID).Items
	if len(children) != 3 || children[0].ID != first.ID || children[1].ID != second.ID || children[2].ID != moved.ID {
		t.Fatalf("drop below another folder's request reordered it: %+v", children)
	}
	if len(model.FindItem(stored.Items, source.ID).Items) != 0 {
		t.Fatal("moved request stayed in its folder")
	}
}

// TestCollectionsDragRequestOutOfFolder leaves a folder for the tree's top level.
func TestCollectionsDragRequestOutOfFolder(t *testing.T) {
	svc := fake.New()
	col, err := svc.Collections.Create("Payments")
	authMust(t, err)
	folder, err := svc.Collections.AddFolder(col.ID, "", "Invoices")
	authMust(t, err)
	moved := collectionsAddRequest(t, svc, col.ID, folder.ID, "Moved", model.MethodGet)
	loose := collectionsAddRequest(t, svc, col.ID, "", "Loose", model.MethodGet)
	h := newHarness(t, svc)
	collectionsPaint(h)
	collectionsDragAt(h, "Moved", "Loose", 0.1)
	stored, _ := svc.Collections.Get(col.ID)
	if len(model.FindItem(stored.Items, folder.ID).Items) != 0 {
		t.Fatal("request stayed in its folder")
	}
	if stored.Items[1].ID != moved.ID || stored.Items[2].ID != loose.ID {
		t.Fatalf("request did not land above the row it was dropped on: %+v", stored.Items)
	}
}

// TestCollectionsDragFolderIntoOwnBranchRefused keeps a folder from being dropped
// inside itself, which would take its children with it.
func TestCollectionsDragFolderIntoOwnBranchRefused(t *testing.T) {
	svc := fake.New()
	col, err := svc.Collections.Create("Payments")
	authMust(t, err)
	parent, err := svc.Collections.AddFolder(col.ID, "", "Parent")
	authMust(t, err)
	child, err := svc.Collections.AddFolder(col.ID, parent.ID, "Child")
	authMust(t, err)
	grand, err := svc.Collections.AddFolder(col.ID, child.ID, "Grandchild")
	authMust(t, err)
	h := newHarness(t, svc)
	collectionsPaint(h)
	for _, drop := range []struct {
		to   string
		rest float32
	}{
		{"Child", 0.5},      // into its own child
		{"Grandchild", 0.9}, // beside a row inside itself
	} {
		collectionsDragAt(h, "Parent", drop.to, drop.rest)
		stored, _ := svc.Collections.Get(col.ID)
		if len(stored.Items) != 1 || stored.Items[0].ID != parent.ID {
			t.Fatalf("drop at %v of %q moved the parent: %+v", drop.rest, drop.to, stored.Items)
		}
		found := model.FindItem(stored.Items, grand.ID)
		if found == nil || model.FindItem(stored.Items, child.ID) == nil {
			t.Fatalf("drop at %v of %q lost the branch: %+v", drop.rest, drop.to, stored.Items)
		}
	}
}

func TestCollectionsActiveRowAndEllipsisRename(t *testing.T) {
	svc := fake.New()
	col, _ := svc.Collections.Create("Payments")
	r := model.NewRequest("invoice")
	r.Name = "List invoices"
	_, _ = svc.Collections.SaveRequest(col.ID, "", r)
	h := newHarness(t, svc)
	h.click(r.Name)
	h.pump()
	if !collectionsRowHit(h, r.Name).Selected {
		t.Fatal("active request has no selected row highlight")
	}
	h.click(fmt.Sprintf(h.App.S.Collections.Actions, r.Name))
	h.click(h.App.S.Collections.Rename)
	collectionsReplace(h, h.App.S.Collections.Name, "All invoices")
	h.click(h.App.S.Collections.Rename)
	h.pump()
	stored, _ := svc.Collections.Get(col.ID)
	if model.FindItem(stored.Items, r.ID).Name != "All invoices" || h.App.Active().Request.Name != "All invoices" {
		t.Fatal("ellipsis rename did not persist")
	}
	if !collectionsRowHit(h, "All invoices").Selected {
		t.Fatal("rename lost the active highlight")
	}
}

func TestCollectionsDragRequestBetweenFolders(t *testing.T) {
	svc := fake.New()
	col, _ := svc.Collections.Create("Payments")
	first, _ := svc.Collections.AddFolder(col.ID, "", "Invoices")
	second, _ := svc.Collections.AddFolder(col.ID, "", "Receipts")
	r := model.NewRequest("invoice")
	r.Name = "List invoices"
	_, _ = svc.Collections.SaveRequest(col.ID, first.ID, r)
	h := newHarness(t, svc)
	h.click(r.Name)
	collectionsDrag(h, r.Name, "Receipts")
	stored, _ := svc.Collections.Get(col.ID)
	if len(model.FindItem(stored.Items, first.ID).Items) != 0 || model.FindItem(model.FindItem(stored.Items, second.ID).Items, r.ID) == nil {
		t.Fatal("drag did not move request between folders")
	}
	if h.App.Active().CollectionID != col.ID || h.App.Active().Request.ID != r.ID {
		t.Fatal("drag changed the open editor's request or collection")
	}
}

func TestCollectionsMoveRequestBetweenCollections(t *testing.T) {
	svc := fake.New()
	source, err := svc.Collections.Create("Archive")
	authMust(t, err)
	target, err := svc.Collections.Create("Payments")
	authMust(t, err)
	request := model.NewRequest("archive-entry")
	request.Name = "Get archive entry"
	request, err = svc.Collections.SaveRequest(source.ID, "", request)
	authMust(t, err)
	h := newHarness(t, svc)
	h.click(request.Name)
	open := h.App.Active()
	h.App.moveCollectionItem(collectionNode{collectionID: source.ID, id: request.ID}, collectionNode{collectionID: target.ID}, ui.TreeDropInside)
	source, _ = svc.Collections.Get(source.ID)
	target, _ = svc.Collections.Get(target.ID)
	if model.FindItem(source.Items, request.ID) != nil || model.FindItem(target.Items, request.ID) == nil {
		t.Fatal("move did not transfer the request between collections")
	}
	if h.App.Active() != open || open.CollectionID != target.ID {
		t.Fatal("moving request left the open editor in its original collection")
	}
}

func TestCollectionsRejectFolderDropIntoChild(t *testing.T) {
	svc := fake.New()
	col, _ := svc.Collections.Create("Payments")
	parent, _ := svc.Collections.AddFolder(col.ID, "", "Invoices")
	child, _ := svc.Collections.AddFolder(col.ID, parent.ID, "Archived")
	h := newHarness(t, svc)
	collectionsDrag(h, "Invoices", "Archived")
	stored, _ := svc.Collections.Get(col.ID)
	if len(stored.Items) != 1 || stored.Items[0].ID != parent.ID || len(stored.Items[0].Items) != 1 || stored.Items[0].Items[0].ID != child.ID {
		t.Fatal("invalid drop changed folder hierarchy")
	}
	collectionsDrag(h, "Invoices", "Invoices")
	stored, _ = svc.Collections.Get(col.ID)
	if len(stored.Items) != 1 || stored.Items[0].ID != parent.ID {
		t.Fatal("folder dropped into itself")
	}
}

func TestCollectionsNewRequestMenuAndLanguages(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			h := newHarness(t)
			settings := h.Svc.Settings.Get()
			settings.Language = string(lang)
			h.App.ApplySettings(settings)
			collectionsPaint(h)
			if !h.shows(h.App.S.Shell.APIs) || h.shows(h.App.S.Collections.NewRequest) {
				t.Fatal("localized sidebar missing or removed footer button still visible")
			}
			before := len(h.App.Tabs())
			h.click(h.App.S.Collections.Add)
			var menuItems []string
			for _, hit := range h.D.Snapshot().Hits {
				if hit.Role == gfx.RoleMenuItem && hit.Bounds.Y >= TitlebarHeight {
					menuItems = append(menuItems, hit.Label)
				}
			}
			labels := h.App.S.Collections
			want := []string{labels.NewFolder, labels.NewRequest, labels.NewWebSocket, h.App.S.Import.Title}
			if !slices.Equal(menuItems, want) {
				t.Fatalf("add menu shows %q, want %q", menuItems, want)
			}
			collectionsOption(h, labels.NewRequest)
			h.pump()
			if len(h.App.Tabs()) != before+1 || h.App.Main != PageWorkbench || h.App.Section != SectionAPIs {
				t.Fatal("creation menu did not open a new workbench tab")
			}
			_, _ = h.Svc.Collections.Create("Payments")
			collectionsPaint(h)
			if !h.shows("Payments") || h.shows(h.App.S.Collections.NewRequest) {
				t.Fatal("collection tree missing or removed footer button still visible")
			}
		})
	}
}

func TestCollectionsFilterKeepsMatchingParents(t *testing.T) {
	svc := fake.New()
	col, _ := svc.Collections.Create("Payments")
	folder, _ := svc.Collections.AddFolder(col.ID, "", "Invoices")
	r := model.NewRequest("invoice")
	r.Name = "List invoices"
	_, _ = svc.Collections.SaveRequest(col.ID, folder.ID, r)
	_, _ = svc.Collections.AddFolder(col.ID, "", "Unrelated")
	other, err := svc.Collections.Create("Z Archive")
	authMust(t, err)
	otherRequest := model.NewRequest("archived-invoice")
	otherRequest.Name = "List archived invoices"
	_, err = svc.Collections.SaveRequest(other.ID, "", otherRequest)
	authMust(t, err)
	h := newHarness(t, svc)
	collectionsDrag(h, "Invoices", "Invoices")
	h.typeInto(h.App.S.Collections.WorkspaceFilter, "LIST")
	h.pump()
	if !workspaceHasSidebarHit(h, "Payments") || !workspaceHasSidebarHit(h, "Invoices") ||
		!workspaceHasSidebarHit(h, r.Name) || workspaceHasSidebarHit(h, "Unrelated") || !workspaceHasSidebarHit(h, otherRequest.Name) {
		t.Fatalf("filter failed to preserve matching request ancestry: %+v", h.App.collections.visible)
	}
	collectionsReplace(h, h.App.S.Collections.WorkspaceFilter, "archived")
	h.pump()
	if !workspaceHasSidebarHit(h, otherRequest.Name) || workspaceHasSidebarHit(h, r.Name) {
		t.Fatal("filter did not find the archived request")
	}
	collectionsReplace(h, h.App.S.Collections.WorkspaceFilter, "")
	h.pump()
	if !h.shows("Unrelated") {
		t.Fatal("clearing filter did not restore tree")
	}
}

func TestCollectionsContextVariablesSaveCancelAndExport(t *testing.T) {
	svc := fake.New()
	col, _ := svc.Collections.Create("Payments")
	col.Variables = []model.KV{{Key: "host", Value: "before"}}
	_ = svc.Collections.Save(col)
	h := newHarness(t, svc)
	h.App.openCollectionSettings(collectionNode{collectionID: col.ID}, collectionSettingsVariables)
	settingsRepaint(t, h)
	requestType(h, "值", "after", true)
	h.click(h.App.S.Collections.DiscardReload)
	h.pump()
	stored, _ := svc.Collections.Get(col.ID)
	if stored.Variables[0].Value != "before" {
		t.Fatal("cancel persisted variables")
	}
	collectionsOption(h, h.App.S.Collections.Variables)
	requestType(h, "值", "after", true)
	collectionsOption(h, h.App.S.Collections.Save)
	h.pump()
	stored, _ = svc.Collections.Get(col.ID)
	if stored.Variables[0].Value != "after" || !h.shows(h.App.S.Collections.SettingsSaved) {
		t.Fatal("variables section did not save edited variables")
	}
	path := filepath.Join(t.TempDir(), "collection.json")
	if err := h.D.QueueSaveFile(path, nil); err != nil {
		t.Fatal(err)
	}
	h.App.exportCollection(col.ID)
	h.pump()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var exported model.Collection
	if err = json.Unmarshal(data, &exported); err != nil {
		t.Fatal(err)
	}
	if exported.ID != col.ID || exported.Variables[0].Value != "after" {
		t.Fatal("exported collection does not contain saved variables")
	}
}

func TestCollectionsLayoutBothThemesAndLanguages(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(lang+"/"+theme, func(t *testing.T) {
				h := newHarness(t)
				settings := h.Svc.Settings.Get()
				settings.Language, settings.Theme = lang, theme
				h.App.ApplySettings(settings)
				h.App.sideSplit.Pos = 220
				collectionsPaint(h)
				check := func() {
					h.click(h.App.S.Shell.APIs)
					collectionsPaint(h)
					for _, issue := range headless.CheckLayout(h.D.Snapshot()) {
						if issue.Bounds.X >= RailWidth && issue.Bounds.X < RailWidth+220 && issue.Bounds.Y > TitlebarHeight {
							t.Errorf("collections sidebar: %s: %q (%s)", issue.Kind, issue.Text, issue.Detail)
						}
					}
				}
				check()
				col, _ := h.Svc.Collections.Create("Payments")
				folder, _ := h.Svc.Collections.AddFolder(col.ID, "", "Invoices")
				r := model.NewRequest("invoice")
				r.Name = "List invoices"
				_, _ = h.Svc.Collections.SaveRequest(col.ID, folder.ID, r)
				check()
			})
		}
	}
}

func TestCollectionsAddMenuUsesSelectedFolder(t *testing.T) {
	h := newHarness(t)
	col := collectionsCreate(h, "Payments")
	h.click("Payments")
	h.click(h.App.S.Collections.Add)
	collectionsOption(h, h.App.S.Collections.NewFolder)
	h.typeInto(h.App.S.Collections.Name, "Invoices")
	h.click(h.App.S.Collections.Create)
	h.pump()
	h.click("Invoices")
	h.click(h.App.S.Collections.Add)
	collectionsOption(h, h.App.S.Collections.NewRequest)
	h.pump()
	stored, _ := h.Svc.Collections.Get(col.ID)
	if len(stored.Items) != 1 || len(stored.Items[0].Items) != 1 || stored.Items[0].Items[0].ID != h.App.Active().Request.ID {
		t.Fatal("creation menu ignored selected folder")
	}
}

func TestCollectionsMoveFolderPreservesChildrenAndOpenTab(t *testing.T) {
	svc := fake.New()
	col, _ := svc.Collections.Create("Payments")
	folder, _ := svc.Collections.AddFolder(col.ID, "", "Invoices")
	other, _ := svc.Collections.Create("Archive")
	r := model.NewRequest("invoice")
	r.Name = "List invoices"
	_, _ = svc.Collections.SaveRequest(col.ID, folder.ID, r)
	h := newHarness(t, svc)
	h.click(r.Name)
	h.App.moveCollectionItem(collectionNode{collectionID: col.ID, id: folder.ID}, collectionNode{collectionID: other.ID}, ui.TreeDropInside)
	source, _ := svc.Collections.Get(col.ID)
	target, _ := svc.Collections.Get(other.ID)
	if model.FindItem(source.Items, folder.ID) != nil || model.FindItem(target.Items, r.ID) == nil || h.App.Active().CollectionID != other.ID {
		t.Fatal("folder move lost children or open editor ownership")
	}
}

type collectionsFailingMove struct {
	service.CollectionService
	sourceID string
}

func (s *collectionsFailingMove) Save(col model.Collection) error {
	if col.ID == s.sourceID {
		return errors.New("disk unavailable")
	}
	return s.CollectionService.Save(col)
}

func TestCollectionsFailedCrossCollectionMoveKeepsOriginal(t *testing.T) {
	svc := fake.New()
	col, _ := svc.Collections.Create("Payments")
	other, _ := svc.Collections.Create("Archive")
	r := model.NewRequest("invoice")
	r.Name = "List invoices"
	_, _ = svc.Collections.SaveRequest(col.ID, "", r)
	svc.Collections = &collectionsFailingMove{CollectionService: svc.Collections, sourceID: col.ID}
	h := newHarness(t, svc)
	h.click(r.Name)
	h.App.moveCollectionItem(collectionNode{collectionID: col.ID, id: r.ID}, collectionNode{collectionID: other.ID}, ui.TreeDropInside)
	collectionsPaint(h)
	source, _ := svc.Collections.Get(col.ID)
	target, _ := svc.Collections.Get(other.ID)
	if model.FindItem(source.Items, r.ID) == nil || model.FindItem(target.Items, r.ID) != nil || h.App.Active().CollectionID != col.ID {
		t.Fatal("failed move lost or duplicated original request")
	}
	if !h.shows("disk unavailable") {
		t.Fatal("failed move did not report error")
	}
}
