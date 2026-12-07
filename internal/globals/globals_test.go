package globals

import (
	"reflect"
	"testing"

	"github.com/apix/apix/internal/model"
)

func TestStorePersistenceAndMutations(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.List()) != 0 {
		t.Fatalf("expected empty store, got %+v", s.List())
	}

	if err := s.Save([]model.KV{
		{Key: "apiBase", Value: "https://global.test"},
		{Key: "disabledKey", Value: "hidden", Disabled: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("token", "abc"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("apiBase", "https://updated.test"); err != nil {
		t.Fatal(err)
	}
	if err := s.Unset("disabledKey"); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []model.KV{
		{Key: "apiBase", Value: "https://updated.test"},
		{Key: "token", Value: "abc"},
	}
	if !reflect.DeepEqual(reopened.Enabled(), want) {
		t.Fatalf("reopened = %+v, want %+v", reopened.Enabled(), want)
	}
}
