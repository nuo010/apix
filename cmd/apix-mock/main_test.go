package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/apix/apix/internal/mockserver"
)

func TestApixMockCLI(t *testing.T) {
	dir := t.TempDir()
	st, err := mockserver.OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := mockserver.DefaultServerConfig("CLI Mock")
	cfg.Port = 0
	saved, err := st.Save(cfg)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	var stdout, stderr bytes.Buffer
	code := run(ctx, []string{"run", "--data-dir", dir, "--server", saved.ID, "--port", "0"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "serving") {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}
}
