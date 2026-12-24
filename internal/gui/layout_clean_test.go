package gui

import (
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/headless"
)

func TestMainPagesLayoutClean(t *testing.T) {
	pages := []struct {
		name     string
		page     MainPage
		settings bool
	}{
		{name: "workbench", page: PageWorkbench},
		{name: "history", page: PageHistory},
		{name: "settings", page: PageWorkbench, settings: true},
	}
	for _, dark := range []bool{false, true} {
		themeName := "light"
		if dark {
			themeName = "dark"
		}
		for _, tc := range pages {
			t.Run(themeName+"/"+tc.name, func(t *testing.T) {
				h := newHarness(t)
				settings := model.DefaultSettings()
				settings.Theme = themeName
				if err := h.Svc.Settings.Save(settings); err != nil {
					t.Fatal(err)
				}
				h.App.ApplySettings(settings)
				h.App.Main = tc.page
				if tc.settings {
					h.App.openSettings()
				}
				if err := h.D.Resize(1280, 800); err != nil {
					t.Fatal(err)
				}
				snap := h.D.Snapshot()
				if tc.settings {
					snap = snapshotOnLayer(snap, settingsDialogLayer)
				}
				if problems := headless.CheckLayout(snap); len(problems) > 0 {
					t.Fatalf("layout problems on %s (%s): %+v", tc.name, themeName, problems)
				}
			})
		}
	}
}
