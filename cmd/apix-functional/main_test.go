package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/apix/apix/internal/functional"
	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/store"
)

func TestApixFunctionalCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	disk, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	req := model.NewRequest("r1")
	req.Name = "Ping"
	req.URL = srv.URL + "/ping"
	req.TestScript = `pm.test("ok", function() { pm.response.to.have.status(200); });`
	if err := disk.Collections().Save(model.Collection{
		Version: model.SchemaVersion,
		ID:      "c1",
		Name:    "Core",
		Items:   []model.Item{{ID: req.ID, Name: req.Name, Type: model.ItemRequest, Request: &req}},
	}); err != nil {
		t.Fatal(err)
	}
	fStore, err := functional.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	suite, err := fStore.Save(functional.Suite{
		Name:  "CI Suite",
		Steps: []functional.Step{{CollectionID: "c1", RequestID: "r1"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--data-dir", dir, "--suite", suite.ID, "--report-format", "junit"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "<testsuite") {
		t.Fatalf("unexpected junit output: %s", stdout.String())
	}
}
