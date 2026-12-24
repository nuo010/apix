package gui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service"
	"github.com/apix/apix/internal/service/fake"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func envReplaceField(h *harness, label, value string) {
	h.t.Helper()
	envClickField(h, label)
	if handled, err := h.D.Shortcut('a'); err != nil || !handled {
		h.t.Fatalf("select field text: handled=%v err=%v", handled, err)
	}
	if err := h.D.Type(value); err != nil {
		h.t.Fatal(err)
	}
}

func envClickField(h *harness, label string) {
	h.t.Helper()
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == label && hit.Role == gfx.RoleTextField {
			b := hit.Bounds
			if err := h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				h.t.Fatal(err)
			}
			return
		}
	}
	h.t.Fatalf("no text field %q", label)
}

// envNameField reports whether the editor shows its inline rename field.
func envNameField(h *harness) bool {
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Role == gfx.RoleTextField && hit.Label == h.App.S.Env.Name {
			return true
		}
	}
	return false
}

func envSelect(h *harness, name string) {
	h.t.Helper()
	h.click(h.App.S.Env.SelectEnvironment)
	h.click(name)
}

func envCaptureRequests(h *harness) <-chan model.Request {
	h.t.Helper()
	received := make(chan model.Request, 8)
	h.Svc.Requests.(*fake.Requests).Fn = func(_ context.Context, req model.Request) (model.Response, error) {
		received <- req
		return model.Response{StatusCode: 200, URL: req.URL}, nil
	}
	return received
}

func envSend(h *harness, received <-chan model.Request) model.Request {
	h.t.Helper()
	h.click(h.App.S.Request.Send)
	h.waitFor("environment request", func() bool { return !h.App.Active().Sending && h.App.Active().Response != nil })
	select {
	case req := <-received:
		return req
	default:
		h.t.Fatal("request fake did not receive the send")
		return model.Request{}
	}
}

func envManage(h *harness) {
	h.t.Helper()
	h.click(h.App.S.Shell.Environments)
	if h.App.Section != SectionEnvironments || h.App.Main != PageWorkbench || !h.App.envReady() {
		h.t.Fatal("Manage environments did not open the environment page")
	}
}

func envAction(h *harness, name, action string) {
	h.t.Helper()
	h.click(name)
	found := false
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == name {
			found = true
			continue
		}
		if found && hit.Label == h.App.S.Env.Actions {
			b := hit.Bounds
			if err := h.D.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				h.t.Fatal(err)
			}
			h.click(action)
			return
		}
	}
	h.t.Fatalf("no actions for %q", name)
}

func TestEnvironmentCreateSelectAndSend(t *testing.T) {
	for _, language := range []string{"zh", "en"} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(language+"/"+theme, func(t *testing.T) {
				svc := fake.New()
				settings := svc.Settings.Get()
				settings.Language, settings.Theme, settings.HistoryLimit = language, theme, 37
				if err := svc.Settings.Save(settings); err != nil {
					t.Fatal(err)
				}
				h := newHarness(t, svc)
				received := envCaptureRequests(h)
				envManage(h)
				if !h.shows(h.App.S.Env.Empty) {
					t.Fatal("missing empty environment page")
				}
				h.click(h.App.S.Env.New)
				if len(svc.Environments.List()) != 1 {
					t.Fatal("sidebar create did not call the service")
				}
				envReplaceField(h, h.App.S.Env.Name, "Development")
				if got := svc.Environments.List()[0].Name; got != "Development" {
					t.Fatalf("typing a name did not save it: %q", got)
				}
				authMust(t, h.D.Key(gfx.KeyEnter, 0))
				if envNameField(h) {
					t.Fatal("Enter left the rename field open")
				}
				envClickField(h, h.App.S.Common.Key)
				if err := h.D.Type("host"); err != nil {
					t.Fatal(err)
				}
				h.typeInto(h.App.S.Common.Value, "https://dev.example.test")
				h.typeInto(h.App.S.Request.Description, "Development host")
				before := svc.Environments.List()[0]
				if len(before.Variables) != 1 || before.Variables[0].Value != "https://dev.example.test" {
					t.Fatal("leaving the value cell did not save")
				}
				authMust(t, h.D.Key(gfx.KeyEnter, 0))
				envs := svc.Environments.List()
				want := []model.KV{{Key: "host", Value: "https://dev.example.test", Description: "Development host"}}
				if len(envs) != 1 || envs[0].Name != "Development" || !reflect.DeepEqual(envs[0].Variables, want) || h.App.env.current().dirty() {
					t.Fatalf("saved environments: %+v", envs)
				}
				h.click(h.App.S.Shell.APIs)
				envSelect(h, "Development")
				settings.ActiveEnvID = envs[0].ID
				if got := svc.Settings.Get(); got != settings {
					t.Fatalf("selection changed other settings: %+v", got)
				}
				h.App.Active().Request.URL = "{{host}}/users"
				h.pump()
				if req := envSend(h, received); req.URL != "https://dev.example.test/users" {
					t.Fatalf("sent URL %q", req.URL)
				}
				reopened := newHarness(t, svc)
				if !reopened.shows("Development") {
					t.Fatal("selection was not restored")
				}
				fallback, err := svc.Environments.Create(h.App.S.Env.DefaultName)
				authMust(t, err)
				settings.DefaultEnvID = fallback.ID
				authMust(t, svc.Settings.Save(settings))
				envSelect(h, fallback.Name)
				settings.ActiveEnvID = fallback.ID
				if got := svc.Settings.Get(); got != settings {
					t.Fatalf("default environment settings: %+v", got)
				}
				if req := envSend(h, received); req.URL != "{{host}}/users" {
					t.Fatalf("empty default environment sent URL %q", req.URL)
				}
			})
		}
	}
}

func TestEnvironmentNamesAreUniqueAndDefaultCannotBeRenamed(t *testing.T) {
	h := newHarness(t)
	authMust(t, h.App.InitializeCollectionWorkspace())
	envManage(h)
	h.click(h.App.S.Env.New)
	h.click(h.App.S.Env.New)
	envs := h.Svc.Environments.List()
	if len(envs) != 3 {
		t.Fatalf("expected default and two new environments, got %+v", envs)
	}
	first := h.App.S.Env.NewEnvironment
	if h.App.env.current().name != first+" -1" {
		t.Fatal("second new environment did not get a unique name")
	}
	envReplaceField(h, h.App.S.Env.Name, "  "+first+"  ")
	authMust(t, h.D.Key(gfx.KeyEnter, 0))
	if !h.shows(h.App.S.Env.NameDuplicate) {
		t.Fatal("duplicate name was not rejected")
	}
	h.click(h.App.S.Env.DefaultName)
	d := h.App.env.current()
	d.name = "renamed"
	h.App.saveEnvironments()
	stored, _ := h.Svc.Environments.Get(d.id)
	if stored.Name != h.App.S.Env.DefaultName {
		t.Fatal("default environment was renamed")
	}
}

func TestEnvironmentOverridesCollectionVariables(t *testing.T) {
	h := newHarness(t)
	received := envCaptureRequests(h)
	col, err := h.Svc.Collections.Create("Collection")
	if err != nil {
		t.Fatal(err)
	}
	col.Variables = []model.KV{{Key: "host", Value: "https://collection.example.test"}, {Key: "path", Value: "users"}}
	if err := h.Svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	env := model.Environment{ID: "dev", Name: "Development", Variables: []model.KV{
		{Key: "host", Value: "https://env.example.test"},
		{Key: "host", Value: "https://disabled.example.test", Disabled: true},
	}}
	if err := h.Svc.Environments.Save(env); err != nil {
		t.Fatal(err)
	}
	h.App.Active().CollectionID = col.ID
	h.App.Active().Request.URL = "{{host}}/{{path}}"
	h.pump()
	envSelect(h, env.Name)
	want := append(append([]model.KV(nil), col.Variables...), env.Variables[0])
	if got := h.App.Vars(); !reflect.DeepEqual(got, want) {
		t.Fatalf("variable precedence: got %+v want %+v", got, want)
	}
	if req := envSend(h, received); req.URL != "https://env.example.test/users" {
		t.Fatalf("environment override: %q", req.URL)
	}
	h.App.setActiveEnvironment("")
	if req := envSend(h, received); req.URL != "https://collection.example.test/users" {
		t.Fatalf("collection fallback: %q", req.URL)
	}
	// Returned variables belong to the send, not the service's backing slice.
	vs := h.App.Vars()
	vs[0].Value = "changed"
	stored, _ := h.Svc.Collections.Get(col.ID)
	if stored.Variables[0].Value != col.Variables[0].Value {
		t.Fatal("Vars aliases stored collection variables")
	}
}

func TestEnvironmentUnresolvedVarsAndTooltip(t *testing.T) {
	h := newHarness(t)
	h.App.Active().Request.URL = "https://{{missing}}/{{ missing }}/{{known}}"
	h.App.Active().Request.Headers = []model.KV{
		{Key: "X-Token", Value: "{{token}}/{{missing}}"},
		{Key: "{{ignored-key}}", Value: "literal"},
		{Key: "X-Disabled", Value: "{{ignored-value}}", Disabled: true},
	}
	env := model.Environment{ID: "dev", Name: "Development", Variables: []model.KV{
		{Key: "known", Value: "value"}, {Key: "token", Value: "disabled", Disabled: true},
	}}
	if err := h.Svc.Environments.Save(env); err != nil {
		t.Fatal(err)
	}
	settings := h.Svc.Settings.Get()
	settings.ActiveEnvID = env.ID
	if err := h.Svc.Settings.Save(settings); err != nil {
		t.Fatal(err)
	}
	if err := h.D.Resize(1280, 800); err != nil {
		t.Fatal(err)
	}
	if got := h.App.UnresolvedVars(); !reflect.DeepEqual(got, []string{"missing", "token"}) {
		t.Fatalf("unresolved variables: %q", got)
	}
	badge := fmt.Sprintf(h.App.S.Env.Unresolved, 2)
	if h.shows(badge) {
		t.Fatal("warning should be a compact dot, not a text badge")
	}
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Label == badge {
			if err := h.D.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			if err := h.D.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			if !h.shows(h.App.S.Env.UnresolvedTip + "missing, token") {
				t.Fatal("tooltip does not list unresolved names")
			}
			return
		}
	}
	t.Fatal("warning badge cannot be hovered")
}

func TestEnvironmentSelectorKeepsLightweightGeometryAndIndicators(t *testing.T) {
	for _, language := range []string{"zh", "en"} {
		for _, mode := range []string{"light", "dark"} {
			for index, name := range []string{"", "Dev", strings.Repeat("很长的环境名称 Long environment ", 8)} {
				t.Run(fmt.Sprintf("%s/%s/%d", language, mode, index), func(t *testing.T) {
					h := newHarness(t)
					settings := h.Svc.Settings.Get()
					settings.Language, settings.Theme, settings.FontSize = language, mode, "large"
					if name != "" {
						authMust(t, h.Svc.Environments.Save(model.Environment{ID: "visual-env", Name: name}))
						settings.ActiveEnvID = "visual-env"
					}
					authMust(t, h.Svc.Environments.Save(model.Environment{ID: "other-env", Name: "Other"}))
					authMust(t, h.Svc.Settings.Save(settings))
					h.App.ApplySettings(settings)
					for _, width := range []int{960, 1440} {
						authMust(t, h.D.Resize(width, 600))
						for _, open := range []bool{false, true} {
							if open {
								titlebarClick(t, h, h.App.S.Env.SelectEnvironment)
								authMust(t, h.D.Move(0, TitlebarHeight+Space6))
								authMust(t, h.D.Advance(time.Second))
							}
							b := collectionLayoutHit(t, h, h.App.S.Env.SelectEnvironment).Bounds
							if b.Height != TitlebarHeight-3*Space1 || b.Width < Space6*4 || b.Width > Space6*7 || b.Y < 0 || b.Bottom() > TitlebarHeight {
								t.Fatalf("selector geometry is not compact: %+v", b)
							}
							arrowX := b.Right() - Space2 - compactIconSize
							textFound, arrowFound, statusFound, surfaceFound := false, false, false, false
							fill := h.App.palette.Sidebar.Mix(h.App.theme.Foreground, 0.02)
							arrowColor := h.App.theme.MutedForeground
							if open {
								fill = h.App.palette.Sidebar.Mix(h.App.theme.Primary, 0.08)
								arrowColor = h.App.theme.Primary
							}
							for _, label := range h.D.Snapshot().Labels {
								if label.Bounds.Y < b.Y || label.Bounds.Bottom() > b.Bottom() || label.Bounds.X < b.X || label.Bounds.X >= b.Right() {
									continue
								}
								textFound = true
								if label.Bounds.Right() > arrowX-Space2+1 || label.Bounds.Width <= 0 || label.Color != h.App.theme.Foreground {
									t.Fatalf("environment name crowds the arrow or loses contrast: %+v", label)
								}
							}
							insideIcon := func(p app.Primitive, left float32) bool {
								if p.Kind != app.TrianglePrimitive || p.Layer != 0 {
									return false
								}
								for _, point := range p.Points {
									if point.X < left || point.X > left+compactIconSize || point.Y < b.Y || point.Y > b.Bottom() {
										return false
									}
								}
								return true
							}
							for _, p := range h.D.Snapshot().Primitives {
								if p.Kind == app.ShadowPrimitive && p.Bounds == b {
									t.Fatal("environment selector still casts a card shadow")
								}
								if p.Kind == app.RectanglePrimitive && p.Bounds.X >= b.X && p.Bounds.Right() <= b.Right() && p.Bounds.Y >= b.Y && p.Bounds.Bottom() <= b.Bottom() && p.Color == fill {
									surfaceFound = true
								}
								if p.Color == arrowColor && insideIcon(p, arrowX) {
									arrowFound = true
								}
								if name != "" && p.Kind == app.RectanglePrimitive && p.Color == h.App.theme.Success && p.Bounds.Width == Space2+1 && p.Bounds.Height == Space2+1 && p.Bounds.X >= b.X+Space2 && p.Bounds.Right() < arrowX {
									statusFound = true
								}
								if name == "" && p.Color == h.App.theme.MutedForeground && insideIcon(p, b.X+Space2) {
									statusFound = true
								}
							}
							if !textFound || !arrowFound || !statusFound || !surfaceFound || h.App.env.picker != open {
								t.Fatalf("selector lost an element: text=%t arrow=%t status=%t surface=%t open=%t", textFound, arrowFound, statusFound, surfaceFound, h.App.env.picker)
							}
							if open {
								choice := collectionLayoutHit(t, h, "Other")
								if choice.Layer == 0 || choice.Bounds.Y < TitlebarHeight || choice.Bounds.Width < Space6*6-2*Space1 {
									t.Fatalf("environment popup is not readable: %+v", choice)
								}
								authMust(t, h.D.Key(gfx.KeyEscape, 0))
								authMust(t, h.D.Advance(time.Second))
							}
						}
					}
				})
			}
		}
	}
}

func TestEnvironmentPickerDoesNotCoverChoicesWithTooltip(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			h := newHarness(t)
			settings := h.Svc.Settings.Get()
			settings.Theme = mode
			h.App.ApplySettings(settings)
			authMust(t, h.Svc.Environments.Save(model.Environment{ID: "dev", Name: "Dev"}))
			h.pump()
			titlebarClick(t, h, h.App.S.Env.SelectEnvironment)
			b := collectionLayoutHit(t, h, h.App.S.Env.SelectEnvironment).Bounds
			authMust(t, h.D.Move(b.X+b.Width/2, b.Y+b.Height/2))
			authMust(t, h.D.Advance(time.Second))
			count := 0
			for _, label := range h.D.Snapshot().Labels {
				if label.Value == h.App.S.Env.DefaultName {
					count++
				}
			}
			if !h.App.env.picker || count != 1 || !h.shows("Dev") {
				t.Fatalf("picker is covered by a tooltip: open=%t labels=%d", h.App.env.picker, count)
			}
		})
	}
}

func TestEnvironmentSidebarRenameDuplicateDeleteAndSetActive(t *testing.T) {
	h := newHarness(t)
	original := model.Environment{Version: model.SchemaVersion, ID: "original", Name: "Original", Variables: []model.KV{{Key: "host", Value: "original", Description: "Original host"}}}
	if err := h.Svc.Environments.Save(original); err != nil {
		t.Fatal(err)
	}
	h.pump()
	envManage(h)
	envAction(h, original.Name, h.App.S.Env.Rename)
	envReplaceField(h, h.App.S.Env.Name, "Renamed")
	authMust(t, h.D.Key(gfx.KeyEnter, 0))
	stored, _ := h.Svc.Environments.Get(original.ID)
	if stored.Name != "Renamed" {
		t.Fatalf("rename did not persist: %+v", stored)
	}
	envAction(h, "Renamed", h.App.S.Env.Duplicate)
	envs := h.Svc.Environments.List()
	if len(envs) != 2 {
		t.Fatalf("duplicate not persisted: %+v", envs)
	}
	copy := h.App.env.current()
	if copy.id == original.ID || copy.name != fmt.Sprintf(h.App.S.Env.CopyName, "Renamed", 1) {
		t.Fatal("duplicate did not get a new identity and name")
	}
	envReplaceField(h, h.App.S.Common.Value, "copy value")
	h.App.commitVariableEditor()
	stored, _ = h.Svc.Environments.Get(original.ID)
	if stored.Variables[0].Value != "original" || stored.Variables[0].Description != "Original host" {
		t.Fatal("duplicate aliases original variables")
	}
	envAction(h, copy.name, h.App.S.Env.SetActive)
	if h.Svc.Settings.Get().ActiveEnvID != copy.id {
		t.Fatal("Set active did not persist")
	}
	envAction(h, copy.name, h.App.S.Env.Delete)
	if !h.App.env.deleteOpen || !h.shows(copy.name) {
		t.Fatalf("delete missing confirmation: %+v", h.D.Snapshot().Labels)
	}
	h.click(h.App.S.Env.Cancel)
	if len(h.Svc.Environments.List()) != 2 {
		t.Fatal("cancel deleted the environment")
	}
	envAction(h, copy.name, h.App.S.Env.Delete)
	h.click(h.App.S.Env.Delete)
	if _, ok := h.Svc.Environments.Get(copy.id); ok || h.Svc.Settings.Get().ActiveEnvID != "" {
		t.Fatal("confirmed delete did not clear active environment")
	}
	if h.App.env.current().id != original.ID {
		t.Fatal("deleting selected environment did not choose remaining row")
	}
}

func TestEnvironmentDefaultCannotBeDeletedAndActiveDeletionUsesDefault(t *testing.T) {
	for _, language := range []string{"zh", "en"} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(language+"/"+mode, func(t *testing.T) {
				h := newHarness(t)
				settings := h.Svc.Settings.Get()
				settings.Language, settings.Theme = language, mode
				authMust(t, h.Svc.Settings.Save(settings))
				h.App.ApplySettings(settings)
				authMust(t, h.App.InitializeCollectionWorkspace())
				fallback, ok := h.App.activeEnvironment()
				if !ok || fallback.ID != h.Svc.Settings.Get().DefaultEnvID {
					t.Fatal("startup did not select the default environment")
				}
				fallback.Variables = []model.KV{{Key: "host", Value: "default.example.test"}}
				authMust(t, h.Svc.Environments.Save(fallback))
				dev, err := h.Svc.Environments.Create("Development")
				authMust(t, err)
				requestRepaint(h)
				envSelect(h, dev.Name)
				envManage(h)
				envAction(h, fallback.Name, h.App.S.Env.Delete)
				if h.App.env.deleteOpen {
					t.Fatal("default environment can be deleted")
				}
				authMust(t, h.D.Key(gfx.KeyEscape, 0))
				envAction(h, dev.Name, h.App.S.Env.Delete)
				h.click(h.App.S.Env.Cancel)
				if h.Svc.Settings.Get().ActiveEnvID != dev.ID {
					t.Fatal("cancel changed the active environment")
				}
				failing := &envFailDelete{EnvironmentService: h.App.Svc.Environments, failID: dev.ID}
				h.App.Svc.Environments = failing
				envAction(h, dev.Name, h.App.S.Env.Delete)
				h.click(h.App.S.Env.Delete)
				if !h.App.env.deleteOpen || h.Svc.Settings.Get().ActiveEnvID != dev.ID || len(h.Svc.Environments.List()) != 2 {
					t.Fatal("failed deletion changed the active environment")
				}
				failing.failID = ""
				h.click(h.App.S.Env.Delete)
				if h.Svc.Settings.Get().ActiveEnvID != fallback.ID || len(h.Svc.Environments.List()) != 1 {
					t.Fatal("deleting the active environment did not select the default")
				}
				h.click(h.App.S.Shell.APIs)
				h.App.Active().Request.URL = "https://{{host}}/users"
				requestRepaint(h)
				received := envCaptureRequests(h)
				if req := envSend(h, received); req.URL != "https://default.example.test/users" {
					t.Fatalf("send did not use the default environment: %q", req.URL)
				}
				titlebarClick(t, h, h.App.S.Env.SelectEnvironment)
				for _, hit := range h.D.Snapshot().Hits {
					if hit.Role == gfx.RoleMenuItem && hit.Bounds.Y >= TitlebarHeight && hit.Label != fallback.Name {
						t.Fatalf("picker offered a non-environment choice: %q", hit.Label)
					}
				}
			})
		}
	}
}

func TestEnvironmentPageAutoSaveAndRowIdentity(t *testing.T) {
	h := newHarness(t)
	env := model.Environment{ID: "dev", Name: "Development", Variables: []model.KV{{Key: "first", Value: "one"}, {Key: "second", Value: "two"}}}
	if err := h.Svc.Environments.Save(env); err != nil {
		t.Fatal(err)
	}
	h.pump()
	envManage(h)
	var secondValueID gfx.ID
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Role == gfx.RoleTextField && hit.Label == h.App.S.Common.Value && hit.Value == "two" {
			secondValueID = hit.ID
		}
	}
	if secondValueID == (gfx.ID{}) {
		t.Fatal("second real variable field missing")
	}
	requestAssertTail(h, 2)
	h.click(h.App.S.Common.Delete)
	found := false
	for _, hit := range h.D.Snapshot().Hits {
		if hit.Role == gfx.RoleTextField && hit.Label == h.App.S.Common.Value && hit.Value == "two" {
			found = true
			if hit.ID != secondValueID {
				t.Fatal("deleting first row changed surviving field identity")
			}
		}
	}
	if !found || len(h.App.env.current().variables) != 1 || h.App.env.current().variables[0].Key != "second" {
		t.Fatal("deleting first row lost the surviving variable")
	}
	requestAssertTail(h, 1)
	envAction(h, env.Name, h.App.S.Env.Rename)
	envReplaceField(h, h.App.S.Env.Name, "renamed")
	stored, _ := h.Svc.Environments.Get(env.ID)
	if stored.Name != "renamed" || len(stored.Variables) != 1 || stored.Variables[0].Key != "second" {
		t.Fatal("typing a name did not save it with the surviving variable")
	}
	envReplaceField(h, h.App.S.Common.Value, "saved on commit")
	h.App.commitVariableEditor()
	stored, _ = h.Svc.Environments.Get(env.ID)
	if stored.Variables[0].Value != "saved on commit" || h.App.env.current().dirty() {
		t.Fatal("committing the editor did not save current environment")
	}
	h.click(h.App.S.Common.Key) // first row's enabled checkbox
	h.App.commitVariableEditor()
	stored, _ = h.Svc.Environments.Get(env.ID)
	if !stored.Variables[0].Disabled {
		t.Fatal("enabled toggle was not saved")
	}
}

func TestEnvironmentHeaderShowsNameAndRenamesInline(t *testing.T) {
	for _, language := range []string{"zh", "en"} {
		for _, theme := range []string{"light", "dark"} {
			for _, size := range [][2]int{{960, 600}, {1280, 800}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", language, theme, size[0], size[1]), func(t *testing.T) {
					svc := fake.New()
					settings := svc.Settings.Get()
					settings.Language, settings.Theme = language, theme
					if err := svc.Settings.Save(settings); err != nil {
						t.Fatal(err)
					}
					env := model.Environment{ID: "dev", Name: "Development", Variables: []model.KV{{Key: "host", Value: "saved"}}}
					if err := svc.Environments.Save(env); err != nil {
						t.Fatal(err)
					}
					h := newHarness(t, svc)
					envManage(h)
					if err := h.D.Resize(size[0], size[1]); err != nil {
						t.Fatal(err)
					}
					text := h.App.S.Env
					for _, label := range []string{text.Save, text.Discard, text.Unsaved} {
						if h.shows(label) {
							t.Fatalf("automatic saving left %q on screen", label)
						}
					}
					if envNameField(h) {
						t.Fatal("the name is an input outside a rename")
					}
					shown := false
					for _, hit := range h.D.Snapshot().Hits {
						b := hit.Bounds
						if hit.Label == env.Name && b.Width > 0 && b.Height > 0 && b.X >= 0 && b.Y >= 0 && b.X+b.Width <= float32(size[0]) && b.Y+b.Height <= float32(size[1]) {
							shown = true
						}
					}
					if !shown {
						t.Fatal("environment name is not shown")
					}
					h.click(env.Name)
					if envNameField(h) {
						t.Fatal("clicking the name turned it into an input")
					}
					envAction(h, env.Name, text.Rename)
					if !envNameField(h) {
						t.Fatal("Rename did not reveal the name field")
					}
					envReplaceField(h, text.Name, "Staging")
					if stored, _ := svc.Environments.Get(env.ID); stored.Name != "Staging" {
						t.Fatal("typing a name did not save it")
					}
					authMust(t, h.D.Key(gfx.KeyEnter, 0))
					if envNameField(h) || !h.shows("Staging") {
						t.Fatal("Enter did not finish the rename")
					}
					envAction(h, "Staging", text.Rename)
					envReplaceField(h, text.Name, "  ")
					authMust(t, h.D.Key(gfx.KeyEnter, 0))
					if !h.shows(text.NameRequired) || !envNameField(h) {
						t.Fatal("a blank name was accepted or hid its error")
					}
					if stored, _ := svc.Environments.Get(env.ID); stored.Name != "Staging" {
						t.Fatal("a blank name was saved")
					}
				})
			}
		}
	}
}

func TestEnvironmentDraftsSurviveRowAndSectionSwitches(t *testing.T) {
	h := newHarness(t)
	for _, env := range []model.Environment{{ID: "a", Name: "A", Variables: []model.KV{{Key: "host", Value: "one"}}}, {ID: "b", Name: "B"}} {
		if err := h.Svc.Environments.Save(env); err != nil {
			t.Fatal(err)
		}
	}
	h.pump()
	envManage(h)
	envReplaceField(h, h.App.S.Common.Value, "draft")
	h.click("B")
	envAction(h, "B", h.App.S.Env.Rename)
	if stored, _ := h.Svc.Environments.Get("a"); stored.Variables[0].Value != "draft" {
		t.Fatal("row switch did not save the edited variable")
	}
	envReplaceField(h, h.App.S.Env.Name, "B draft")
	authMust(t, h.D.Key(gfx.KeyEnter, 0))
	if stored, _ := h.Svc.Environments.Get("a"); stored.Name != "A" {
		t.Fatal("saving B persisted another environment's draft")
	}
	h.click(h.App.S.Shell.APIs)
	envManage(h)
	if stored, _ := h.Svc.Environments.Get("b"); stored.Name != "B draft" || !h.shows("B draft") {
		t.Fatal("section switch lost the saved name")
	}
	h.click("B draft")
	if h.App.env.current().id != "b" || envNameField(h) {
		t.Fatal("reopening the section reopened the finished rename")
	}
}

func TestEnvironmentSidebarKeyboardContextMenu(t *testing.T) {
	h := newHarness(t)
	if err := h.Svc.Environments.Save(model.Environment{ID: "dev", Name: "Development"}); err != nil {
		t.Fatal(err)
	}
	h.pump()
	envManage(h)
	h.click("Development")
	if err := h.D.Key(gfx.KeyF10, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	h.click(h.App.S.Env.SetActive)
	if h.Svc.Settings.Get().ActiveEnvID != "dev" {
		t.Fatal("context menu did not set active environment")
	}
}

type envFailSave struct {
	service.EnvironmentService
	fail bool
}

func (s *envFailSave) Save(env model.Environment) error {
	if s.fail {
		return errors.New("write failed")
	}
	return s.EnvironmentService.Save(env)
}

func TestEnvironmentSaveFailureKeepsDraftForRetry(t *testing.T) {
	svc := fake.New()
	failing := &envFailSave{EnvironmentService: svc.Environments, fail: true}
	svc.Environments = failing
	h := newHarness(t, svc)
	envManage(h)
	h.click(h.App.S.Env.New)
	envReplaceField(h, h.App.S.Env.Name, "Retry")
	if !h.shows("write failed") || h.App.env.current() == nil || !h.App.env.current().dirty() {
		t.Fatal("failed Save lost draft or hid error")
	}
	failing.fail = false
	authMust(t, h.D.Key(gfx.KeyEnter, 0))
	if envs := svc.Environments.List(); len(envs) != 1 || envs[0].Name != "Retry" {
		t.Fatalf("retry lost edits: %+v", envs)
	}
}

func TestEnvironmentNameRequiredBeforeSaving(t *testing.T) {
	h := newHarness(t)
	envManage(h)
	h.click(h.App.S.Env.New)
	envReplaceField(h, h.App.S.Env.Name, "  ")
	authMust(t, h.D.Key(gfx.KeyEnter, 0))
	if !h.shows(h.App.S.Env.NameRequired) || h.Svc.Environments.List()[0].Name != h.App.S.Env.NewEnvironment {
		t.Fatal("blank name was saved or validation was hidden")
	}
	envReplaceField(h, h.App.S.Env.Name, "  Development  ")
	authMust(t, h.D.Key(gfx.KeyEnter, 0))
	if envs := h.Svc.Environments.List(); len(envs) != 1 || envs[0].Name != "Development" {
		t.Fatalf("name correction was not saved: %+v", envs)
	}
}

type envFailSettings struct{ service.SettingsService }

func (s *envFailSettings) Save(model.Settings) error { return errors.New("settings write failed") }

func TestEnvironmentSelectionFailurePreservesSettings(t *testing.T) {
	svc := fake.New()
	if err := svc.Environments.Save(model.Environment{ID: "dev", Name: "Development"}); err != nil {
		t.Fatal(err)
	}
	settings := svc.Settings.Get()
	svc.Settings = &envFailSettings{SettingsService: svc.Settings}
	h := newHarness(t, svc)
	envSelect(h, "Development")
	if got := svc.Settings.Get(); got != settings || !h.shows("settings write failed") {
		t.Fatalf("failed settings Save: settings=%+v", got)
	}
	if len(h.App.Vars()) != 0 || !h.shows(h.App.S.Env.DefaultName) {
		t.Fatal("failed selection was used instead of persisted settings")
	}
}

type envFailDelete struct {
	service.EnvironmentService
	failID string
}

func (s *envFailDelete) Delete(id string) error {
	if id == s.failID {
		return errors.New("delete failed")
	}
	if _, ok := s.EnvironmentService.Get(id); !ok {
		return fake.ErrNotFound
	}
	return s.EnvironmentService.Delete(id)
}

func TestEnvironmentDeleteFailureKeepsConfirmationAndCanRetry(t *testing.T) {
	svc := fake.New()
	if err := svc.Environments.Save(model.Environment{ID: "a", Name: "A"}); err != nil {
		t.Fatal(err)
	}
	settings := svc.Settings.Get()
	settings.ActiveEnvID = "a"
	if err := svc.Settings.Save(settings); err != nil {
		t.Fatal(err)
	}
	failing := &envFailDelete{EnvironmentService: svc.Environments, failID: "a"}
	svc.Environments = failing
	h := newHarness(t, svc)
	envManage(h)
	envAction(h, "A", h.App.S.Env.Delete)
	h.click(h.App.S.Env.Delete)
	if !h.shows("delete failed") || !h.App.env.deleteOpen || len(svc.Environments.List()) != 1 || svc.Settings.Get() != settings {
		t.Fatal("failed delete lost environment or active selection")
	}
	failing.failID = ""
	h.click(h.App.S.Env.Delete)
	if h.App.env.deleteOpen || len(svc.Environments.List()) != 0 || svc.Settings.Get().ActiveEnvID != "" {
		t.Fatal("delete retry did not finish")
	}
	if !h.shows(h.App.S.Env.Empty) {
		t.Fatal("last deletion did not show empty state")
	}
}

func BenchmarkEnvironmentPaint(b *testing.B) {
	for _, editor := range []bool{false, true} {
		b.Run(fmt.Sprintf("editor=%v", editor), func(b *testing.B) {
			svc := fake.New()
			if err := svc.Environments.Save(model.Environment{ID: "dev", Name: "Development", Variables: []model.KV{{Key: "host", Value: "https://example.test"}}}); err != nil {
				b.Fatal(err)
			}
			a := New(svc)
			if editor {
				a.openEnvironments()
			}
			page := ui.NewPage(ui.PageConfig{View: a.Page, Theme: &a.theme})
			config := ui.Configure(page, app.Config{Width: 1280, Height: 800})
			d, err := app.NewDriver(config, nil)
			if err != nil {
				b.Fatal(err)
			}
			defer d.Close()
			for range 5 {
				config.Invalidator.Invalidate()
				if err := d.Pump(); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				config.Invalidator.Invalidate()
				if err := d.Pump(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestEnvironmentVariableSearchKeepsHiddenRowsAndEdits(t *testing.T) {
	h := newHarness(t)
	env := model.Environment{ID: "dev", Name: "Development", Variables: []model.KV{
		{Key: "host", Value: "api.example.test"},
		{Key: "token", Value: "secret"},
	}}
	if err := h.Svc.Environments.Save(env); err != nil {
		t.Fatal(err)
	}
	h.pump()
	envManage(h)
	text := h.App.S.Env
	h.typeInto(text.SearchVars, "token")
	if h.shows("api.example.test") || !h.shows("secret") {
		t.Fatal("variable search did not filter rows")
	}
	envReplaceField(h, h.App.S.Common.Value, "rotated")
	h.click(text.ClearSearch)
	if !h.shows("api.example.test") || !h.shows("rotated") {
		t.Fatal("clearing search lost the hidden row or the edit")
	}
	h.typeInto(text.SearchVars, "TOKEN")
	if !h.shows("rotated") {
		t.Fatal("case-insensitive variable search did not match")
	}
	h.click(text.CaseSensitive)
	if h.shows("rotated") || !h.shows(text.NoVarMatches) {
		t.Fatal("case-sensitive variable search still matched")
	}
	h.click(text.CaseSensitive)
	h.click(text.ClearSearch)
	h.typeInto(text.SearchVars, "hos")
	h.click(text.WholeWord)
	if h.shows("api.example.test") || !h.shows(text.NoVarMatches) {
		t.Fatal("whole-word variable search matched a partial key")
	}
	h.click(text.WholeWord)
	if !h.shows("api.example.test") {
		t.Fatal("turning whole-word off did not restore rows")
	}
	h.App.commitVariableEditor()
	stored, _ := h.Svc.Environments.Get(env.ID)
	if len(stored.Variables) != 2 || stored.Variables[0].Value != "api.example.test" || stored.Variables[1].Value != "rotated" {
		t.Fatalf("saving after search lost rows: %#v", stored.Variables)
	}
}
