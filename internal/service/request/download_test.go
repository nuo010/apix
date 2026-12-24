package request_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/request"
)

func TestLargeDownloadStreamsKnownUnknownAndGzip(t *testing.T) {
	body := bytes.Repeat([]byte("apix-download\x00\xff"), (12<<20)/15)
	for _, mode := range []string{"known", "unknown", "gzip"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Disposition", `attachment; filename="archive.bin"`)
				if mode == "known" {
					w.Header().Set("Content-Length", strconv.Itoa(len(body)))
				} else if mode == "gzip" {
					w.Header().Set("Content-Encoding", "gzip")
				}
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				if mode == "gzip" {
					gz := gzip.NewWriter(w)
					_, _ = gz.Write(body)
					_ = gz.Close()
				} else {
					_, _ = w.Write(body)
				}
			}))
			defer server.Close()
			path := filepath.Join(t.TempDir(), "archive.bin")
			confirmed := 0
			var updates []request.DownloadProgress
			ctx := request.WithDownloadObserver(context.Background(), request.DownloadObserver{
				Confirm: func(_ context.Context, metadata model.Response, total int64) (string, error) {
					confirmed++
					if metadata.Header("Content-Disposition") == "" || len(metadata.Body) != 0 {
						t.Fatal("confirmation did not contain bounded response metadata")
					}
					if mode == "known" && total != int64(len(body)) || mode != "known" && total != -1 {
						t.Fatalf("total = %d for %s", total, mode)
					}
					return path, nil
				},
				Progress: func(p request.DownloadProgress) { updates = append(updates, p) },
			})
			req := model.NewRequest("test")
			req.URL = server.URL
			resp, err := request.New().Send(ctx, req, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, body) {
				t.Fatalf("download mismatch: size=%d error=%v", len(got), err)
			}
			if confirmed != 1 || resp.Size != int64(len(body)) || len(resp.Body) != 0 || resp.Truncated || resp.DownloadedFile != path {
				t.Fatalf("streamed response: confirmed=%d size=%d kept=%d truncated=%t path=%q", confirmed, resp.Size, len(resp.Body), resp.Truncated, resp.DownloadedFile)
			}
			if len(updates) < 2 || updates[len(updates)-1].Received != int64(len(body)) {
				t.Fatalf("missing final download progress: %+v", updates)
			}
			for i := 1; i < len(updates); i++ {
				if updates[i].Received < updates[i-1].Received {
					t.Fatal("download progress moved backwards")
				}
			}
			files, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".apix-download-*"))
			if len(files) != 0 {
				t.Fatalf("left partial files: %v", files)
			}
		})
	}
}

func TestDownloadObserverDoesNotPromptForHEAD(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "33554432")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	ctx := request.WithDownloadObserver(context.Background(), request.DownloadObserver{
		Confirm: func(context.Context, model.Response, int64) (string, error) {
			t.Fatal("HEAD response asked to download a nonexistent body")
			return "", nil
		},
	})
	req := model.NewRequest("test")
	req.URL, req.Method = server.URL, model.MethodHead
	resp, err := request.New().Send(ctx, req, nil)
	if err != nil || resp.Size != 0 || resp.DownloadedFile != "" {
		t.Fatalf("HEAD response: size=%d file=%q error=%v", resp.Size, resp.DownloadedFile, err)
	}
}

type downloadTransportFunc func(*http.Request) (*http.Response, error)

func (f downloadTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type downloadCountingBody struct {
	io.Reader
	read   int
	cancel context.CancelFunc
}

func (r *downloadCountingBody) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.read += n
	if r.cancel != nil && r.read > 64<<10 {
		r.cancel()
	}
	return n, err
}

func (r *downloadCountingBody) Close() error { return nil }

func TestLargeDownloadConfirmationPrecedesBodyReadAndCanDecline(t *testing.T) {
	reader := &downloadCountingBody{Reader: bytes.NewReader(make([]byte, 12<<20))}
	svc := request.New()
	svc.Transport = downloadTransportFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: reader, ContentLength: 12 << 20, Request: req}, nil
	})
	ctx := request.WithDownloadObserver(context.Background(), request.DownloadObserver{
		Confirm: func(_ context.Context, _ model.Response, total int64) (string, error) {
			if reader.read != 0 || total != 12<<20 {
				t.Fatalf("read before confirmation: %d, total=%d", reader.read, total)
			}
			return "", context.Canceled
		},
	})
	req := model.NewRequest("test")
	req.URL = "http://localhost/download"
	_, err := svc.Send(ctx, req, nil)
	if !errors.Is(err, context.Canceled) || reader.read != 0 {
		t.Fatalf("declined download: read=%d error=%v", reader.read, err)
	}
}

func TestLargeDownloadCancelPreservesExistingFileAndCleansPartial(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := &downloadCountingBody{Reader: bytes.NewReader(make([]byte, 12<<20)), cancel: cancel}
	svc := request.New()
	svc.Transport = downloadTransportFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: reader, ContentLength: 12 << 20, Request: req}, nil
	})
	path := filepath.Join(t.TempDir(), "existing.bin")
	if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx = request.WithDownloadObserver(ctx, request.DownloadObserver{
		Confirm: func(context.Context, model.Response, int64) (string, error) { return path, nil },
	})
	req := model.NewRequest("test")
	req.URL = "http://localhost/download"
	resp, err := svc.Send(ctx, req, nil)
	if !errors.Is(err, context.Canceled) || resp.DownloadedFile != "" {
		t.Fatalf("cancel result: path=%q error=%v", resp.DownloadedFile, err)
	}
	got, _ := os.ReadFile(path)
	files, _ := os.ReadDir(filepath.Dir(path))
	if string(got) != "existing" || len(files) != 1 {
		t.Fatalf("cancellation overwrote file or left partials: contents=%q files=%v", got, files)
	}
}

func TestDownloadObserverKeepsSmallResponsesAndExplicitLimits(t *testing.T) {
	body := bytes.Repeat([]byte("x"), 2<<20)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
	defer server.Close()
	ctx := request.WithDownloadObserver(context.Background(), request.DownloadObserver{
		Confirm: func(context.Context, model.Response, int64) (string, error) {
			t.Fatal("small response asked for confirmation")
			return "", nil
		},
	})
	for _, cap := range []int{0, 1, -1} {
		req := model.NewRequest("test")
		req.URL, req.Options.ResponseDownloadMB = server.URL, cap
		resp, err := request.New().Send(ctx, req, nil)
		if err != nil {
			t.Fatal(err)
		}
		want := len(body)
		if cap == 1 {
			want = 1 << 20
		}
		if len(resp.Body) != want || resp.Truncated != (cap == 1) || resp.DownloadedFile != "" {
			t.Fatalf("cap=%d kept=%d truncated=%t file=%q", cap, len(resp.Body), resp.Truncated, resp.DownloadedFile)
		}
	}
}
