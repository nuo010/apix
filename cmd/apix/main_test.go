package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
)

func TestAllowMultipleInstancesSetting(t *testing.T) {
	dir := t.TempDir()
	if allowMultipleInstances(dir) {
		t.Fatal("missing settings.json should default to false")
	}

	s := model.DefaultSettings()
	if err := storage.WriteJSON(filepath.Join(dir, "settings.json"), s); err != nil {
		t.Fatal(err)
	}
	if allowMultipleInstances(dir) {
		t.Fatal("default settings.json should disallow multiple instances")
	}

	s.AllowMultipleInstances = true
	if err := storage.WriteJSON(filepath.Join(dir, "settings.json"), s); err != nil {
		t.Fatal(err)
	}
	if !allowMultipleInstances(dir) {
		t.Fatal("settings.json with allowMultipleInstances=true should return true")
	}

	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if allowMultipleInstances(dir) {
		t.Fatal("malformed settings.json should fall back to false")
	}
}
