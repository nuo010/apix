package gui

import (
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/vivaui/viva/headless"
)

func TestMainPagesLayoutClean(t *testing.T) {
	pages := []struct {
		name string
		page MainPage
	}{
		{name: "workbench", page: PageWorkbench},
		{name: "history", page: PageHistory},
		{name: "settings", page: PageSettings},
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
				h.pump()
				if problems := headless.CheckLayout(h.D.Snapshot()); len(problems) > 0 {
					t.Fatalf("layout problems on %s (%s): %+v", tc.name, themeName, problems)
				}
			})
		}
	}
}
