package syncing

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
)

func TestAuthEncryptedSnapshotCarriesHierarchy(t *testing.T) {
	t.Setenv("APIX_HOME", t.TempDir())
	r := model.NewRequest("r")
	r.Name, r.Auth = "Private", model.Auth{Type: model.AuthInherit}
	col := model.Collection{ID: "col", Name: "API", Version: 1, Auth: model.Auth{Type: model.AuthBearer, Token: "root-private-marker"}, Items: []model.Item{{ID: "f", Name: "Shared", Type: model.ItemFolder, Auth: model.Auth{Type: model.AuthAPIKey, Key: "X-Key", Value: "{{folder_private}}"}, Items: []model.Item{{ID: r.ID, Name: r.Name, Type: model.ItemRequest, Request: &r}}}}}
	svc := fake.New()
	if err := svc.Collections.Save(col); err != nil {
		t.Fatal(err)
	}
	sealed, err := Seal(Capture(svc), "local-fixture-password")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("root-private-marker")) || bytes.Contains(sealed, []byte("folder_private")) {
		t.Fatal("encrypted snapshot contains plaintext auth")
	}
	opened, err := Open(sealed, "local-fixture-password")
	if err != nil {
		t.Fatal(err)
	}
	restored := fake.New()
	if err := Apply(restored, opened); err != nil {
		t.Fatal(err)
	}
	got, ok := restored.Collections.Get(col.ID)
	if !ok || !reflect.DeepEqual(got, col) {
		t.Fatalf("encrypted auth restore mismatch: %#v", got)
	}
}
