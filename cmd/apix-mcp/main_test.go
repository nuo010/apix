package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestApixMCPCLI(t *testing.T) {
	dir := t.TempDir()
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n")
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--data-dir", dir}, in, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"jsonrpc":"2.0"`) {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}
}
