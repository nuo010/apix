package update

import (
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

func TestDiagnosticsFromBuildInfo(t *testing.T) {
	info := &debug.BuildInfo{
		GoVersion: "go1.26.0",
		Deps: []*debug.Module{
			{Path: "github.com/robertkrimen/otto", Version: "v0.5.1"},
			{Path: vivaModulePath, Version: "v0.6.7"},
		},
	}

	got := diagnosticsFrom("0.14.0", "windows/amd64", "go1.25.0", info)
	want := Diagnostics{
		Version:  "0.14.0",
		Platform: "windows/amd64",
		Go:       "go1.26.0",
		Viva:     "v0.6.7",
	}
	if got != want {
		t.Fatalf("diagnostics = %+v, want %+v", got, want)
	}
	if s := got.VersionSummary(); s != "0.14.0 · windows/amd64" {
		t.Fatalf("VersionSummary = %q", s)
	}
	if s := got.RuntimeSummary(); s != "go1.26.0 · Viva v0.6.7" {
		t.Fatalf("RuntimeSummary = %q", s)
	}
	wantReport := strings.Join([]string{
		"apix: 0.14.0",
		"Platform: windows/amd64",
		"Go: go1.26.0",
		"Viva: v0.6.7",
	}, "\n")
	if report := got.Report(); report != wantReport {
		t.Fatalf("Report =\n%s\nwant:\n%s", report, wantReport)
	}
}

func TestDiagnosticsReplaceAndFallback(t *testing.T) {
	t.Run("replaced viva", func(t *testing.T) {
		info := &debug.BuildInfo{
			GoVersion: "go1.26.0",
			Deps: []*debug.Module{
				{
					Path:    vivaModulePath,
					Version: "v0.6.0",
					Replace: &debug.Module{
						Path:    vivaModulePath,
						Version: "v0.6.1-0.20261130071236-2656d8cad269",
					},
				},
			},
		}
		got := diagnosticsFrom("0.14.0", "darwin/arm64", "go1.26.0", info)
		if got.Viva != "v0.6.1-0.20261130071236-2656d8cad269" {
			t.Fatalf("Viva = %q, want replaced version", got.Viva)
		}
	})

	t.Run("nil build info falls back cleanly", func(t *testing.T) {
		got := diagnosticsFrom("", "", "", nil)
		want := Diagnostics{
			Version:  unknownValue,
			Platform: unknownValue,
			Go:       unknownValue,
			Viva:     unknownValue,
		}
		if got != want {
			t.Fatalf("diagnostics = %+v, want %+v", got, want)
		}
	})
}

func TestReadDiagnosticsPopulatesRuntimeFields(t *testing.T) {
	got := ReadDiagnostics()
	if got.Version != Current {
		t.Fatalf("Version = %q, want %q", got.Version, Current)
	}
	wantPlatform := runtime.GOOS + "/" + runtime.GOARCH
	if got.Platform != wantPlatform {
		t.Fatalf("Platform = %q, want %q", got.Platform, wantPlatform)
	}
	if !strings.HasPrefix(got.Go, "go") {
		t.Fatalf("Go = %q, want go* version", got.Go)
	}
	if got.Viva == "" {
		t.Fatal("Viva must not be empty")
	}
}
