package gui

import (
	"testing"

	"github.com/apix/apix/internal/i18n"
)

func TestWorkbenchAndSettingsOmitWelcomeGuide(t *testing.T) {
	for _, locale := range []struct {
		lang   i18n.Lang
		labels []string
	}{
		{"zh", []string{"开始使用", "打开指南", "重新查看指南", "欢迎使用 apix"}},
		{"en", []string{"Getting started", "Open guide", "Replay guide", "Welcome to apix"}},
	} {
		t.Run(string(locale.lang), func(t *testing.T) {
			t.Setenv("APIX_HOME", t.TempDir())
			h := newHarness(t)
			settings := h.Svc.Settings.Get()
			settings.Language = string(locale.lang)
			if err := h.Svc.Settings.Save(settings); err != nil {
				t.Fatal(err)
			}
			h.App.ApplySettings(settings)
			h.App.Main = PageWorkbench
			h.pump()
			for _, label := range locale.labels {
				if h.shows(label) {
					t.Fatalf("workbench still shows %q", label)
				}
			}
			h.App.openSettings()
			h.pump()
			for _, label := range locale.labels {
				if h.shows(label) {
					t.Fatalf("settings dialog still shows %q", label)
				}
			}
		})
	}
}
