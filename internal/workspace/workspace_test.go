package workspace

import (
	"path/filepath"
	"testing"

	"github.com/apix/apix/internal/storage"
)

func TestRegistryResolvesExistingWorkspace(t *testing.T) {
	baseDir := t.TempDir()
	reg, err := OpenRegistry(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reg.Active(); !got.Default || got.Path != baseDir {
		t.Fatalf("expected default workspace at %s, got %+v", baseDir, got)
	}

	dir := filepath.Join(baseDir, "workspaces", "team")
	if err := storage.WriteJSON(filepath.Join(baseDir, registryFileName), registryFile{
		Version: 1, ActiveID: "team",
		Workspaces: []Workspace{{ID: "team", Name: "Team API", Path: dir, Type: TypeGit}},
	}); err != nil {
		t.Fatal(err)
	}
	reg, err = OpenRegistry(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "team"} {
		if got, err := reg.ResolveDir(id); err != nil || got != dir {
			t.Fatalf("ResolveDir(%q) = %q, %v, want %q", id, got, err, dir)
		}
	}
}
