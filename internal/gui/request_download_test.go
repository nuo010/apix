package gui

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
	requestservice "github.com/apix/apix/internal/service/request"
	"github.com/vivaui/viva/app"
)

func TestRequestDownloadSaveOptions(t *testing.T) {
	tests := []struct {
		name        string
		fallback    string
		allFiles    string
		resp        *model.Response
		requestURL  string
		wantName    string
		wantExt     string
		wantFilters []app.FileFilter
	}{
		{
			name:     "content-disposition quoted filename",
			fallback: "响应.bin",
			allFiles: "所有文件",
			resp: &model.Response{
				URL: "http://127.0.0.1:8080/download",
				Headers: []model.KV{
					{Key: "Content-Disposition", Value: `attachment; filename="apix-sample.txt"`},
					{Key: "Content-Type", Value: "text/plain; charset=utf-8"},
				},
			},
			wantName: "apix-sample.txt",
			wantExt:  "txt",
			wantFilters: []app.FileFilter{
				{Name: "TXT", Pattern: "*.txt"},
				{Name: "所有文件", Pattern: "*.*"},
			},
		},
		{
			name:     "content-disposition rfc5987 utf8 filename",
			fallback: "响应.bin",
			allFiles: "所有文件",
			resp: &model.Response{
				Headers: []model.KV{
					{Key: "Content-Disposition", Value: `attachment; filename="fallback.bin"; filename*=UTF-8''%E6%B5%8B%E8%AF%95%E6%8A%A5%E5%91%8A.pdf`},
				},
			},
			wantName: "测试报告.pdf",
			wantExt:  "pdf",
			wantFilters: []app.FileFilter{
				{Name: "PDF", Pattern: "*.pdf"},
				{Name: "所有文件", Pattern: "*.*"},
			},
		},
		{
			name:     "content-disposition unquoted utf8 with spaces",
			fallback: "响应.bin",
			allFiles: "所有文件",
			resp: &model.Response{
				Headers: []model.KV{
					{Key: "Content-Disposition", Value: `attachment; filename=测试 报告.docx`},
				},
			},
			wantName: "测试 报告.docx",
			wantExt:  "docx",
			wantFilters: []app.FileFilter{
				{Name: "DOCX", Pattern: "*.docx"},
				{Name: "所有文件", Pattern: "*.*"},
			},
		},
		{
			name:     "content-disposition sanitized path traversal and illegal chars",
			fallback: "响应.bin",
			allFiles: "所有文件",
			resp: &model.Response{
				Headers: []model.KV{
					{Key: "Content-Disposition", Value: `attachment; filename="../../etc/evil:name?.txt"`},
				},
			},
			wantName: "evil_name_.txt",
			wantExt:  "txt",
			wantFilters: []app.FileFilter{
				{Name: "TXT", Pattern: "*.txt"},
				{Name: "所有文件", Pattern: "*.*"},
			},
		},
		{
			name:     "content-disposition filename without extension",
			fallback: "response.bin",
			allFiles: "All files",
			resp: &model.Response{
				Headers: []model.KV{
					{Key: "Content-Disposition", Value: `attachment; filename="README"`},
					{Key: "Content-Type", Value: "application/octet-stream"},
				},
			},
			wantName: "README",
			wantExt:  "",
			wantFilters: []app.FileFilter{
				{Name: "All files", Pattern: "*.*"},
			},
		},
		{
			name:     "url filename with extension",
			fallback: "响应.bin",
			allFiles: "所有文件",
			resp: &model.Response{
				URL:     "https://example.test/files/logo.png?v=2",
				Headers: []model.KV{{Key: "Content-Type", Value: "image/png"}},
			},
			wantName: "logo.png",
			wantExt:  "png",
			wantFilters: []app.FileFilter{
				{Name: "PNG", Pattern: "*.png"},
				{Name: "所有文件", Pattern: "*.*"},
			},
		},
		{
			name:     "url basename without extension gets content-type extension",
			fallback: "响应.bin",
			allFiles: "所有文件",
			resp: &model.Response{
				URL:     "https://example.test/api/v1/users",
				Headers: []model.KV{{Key: "Content-Type", Value: "application/json; charset=utf-8"}},
			},
			wantName: "users.json",
			wantExt:  "json",
			wantFilters: []app.FileFilter{
				{Name: "JSON", Pattern: "*.json"},
				{Name: "所有文件", Pattern: "*.*"},
			},
		},
		{
			name:     "root url uses localized fallback stem with content-type extension",
			fallback: "响应.bin",
			allFiles: "所有文件",
			resp: &model.Response{
				URL:     "https://example.test/",
				Headers: []model.KV{{Key: "Content-Type", Value: "text/html; charset=utf-8"}},
			},
			wantName: "响应.html",
			wantExt:  "html",
			wantFilters: []app.FileFilter{
				{Name: "HTML", Pattern: "*.html"},
				{Name: "所有文件", Pattern: "*.*"},
			},
		},
		{
			name:     "empty metadata falls back to default name",
			fallback: "response.bin",
			allFiles: "All files",
			resp:     &model.Response{},
			wantName: "response.bin",
			wantExt:  "bin",
			wantFilters: []app.FileFilter{
				{Name: "BIN", Pattern: "*.bin"},
				{Name: "All files", Pattern: "*.*"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := requestDownloadSaveOptions("Send and download", tc.fallback, tc.allFiles, tc.resp, tc.requestURL)
			if got.SuggestedName != tc.wantName {
				t.Errorf("SuggestedName = %q, want %q", got.SuggestedName, tc.wantName)
			}
			if got.DefaultExtension != tc.wantExt {
				t.Errorf("DefaultExtension = %q, want %q", got.DefaultExtension, tc.wantExt)
			}
			if !reflect.DeepEqual(got.Filters, tc.wantFilters) {
				t.Errorf("Filters = %#v, want %#v", got.Filters, tc.wantFilters)
			}
		})
	}
}

func TestSendDownloadSuggestsFilenameFromResponse(t *testing.T) {
	svc := fake.New()
	svc.Requests.(*fake.Requests).Fn = func(_ context.Context, _ model.Request) (model.Response, error) {
		return model.Response{
			StatusCode: 200,
			Status:     "200 OK",
			URL:        "http://127.0.0.1:8080/download",
			Headers: []model.KV{
				{Key: "Content-Disposition", Value: `attachment; filename="apix-sample.txt"`},
				{Key: "Content-Type", Value: "text/plain; charset=utf-8"},
			},
			Body: []byte("apix 下载测试\n"),
		}, nil
	}
	h := newHarness(t, svc)
	tab := h.App.Active()
	tab.Request.URL = "http://127.0.0.1:8080/download"
	requestRepaint(h)

	path := filepath.Join(t.TempDir(), "apix-sample.txt")
	if err := h.D.QueueSaveFile(path, nil); err != nil {
		t.Fatal(err)
	}
	h.click(h.App.S.Request.Send)
	h.waitFor("response", func() bool { return !tab.Sending && tab.Response != nil })
	h.click(h.App.S.Response.Download)

	h.waitFor("downloaded file written", func() bool {
		data, err := os.ReadFile(path)
		return err == nil && string(data) == "apix 下载测试\n"
	})
	opts, ok := h.D.LastSaveFileRequest()
	if !ok {
		t.Fatal("expected SaveFile to be invoked")
	}
	if opts.SuggestedName != "apix-sample.txt" {
		t.Fatalf("SuggestedName = %q, want %q", opts.SuggestedName, "apix-sample.txt")
	}
	if opts.DefaultExtension != "txt" {
		t.Fatalf("DefaultExtension = %q, want %q", opts.DefaultExtension, "txt")
	}
	wantFilters := []app.FileFilter{
		{Name: "TXT", Pattern: "*.txt"},
		{Name: h.App.S.Request.DownloadAllFiles, Pattern: "*.*"},
	}
	if !reflect.DeepEqual(opts.Filters, wantFilters) {
		t.Fatalf("Filters = %#v, want %#v", opts.Filters, wantFilters)
	}
}

func TestSendDownloadCancelAfterResponseKeepsResponseWithoutWriting(t *testing.T) {
	svc := fake.New()
	svc.Requests.(*fake.Requests).Fn = func(_ context.Context, _ model.Request) (model.Response, error) {
		return model.Response{
			StatusCode: 200,
			Status:     "200 OK",
			URL:        "http://127.0.0.1:8080/files/archive.zip",
			Headers:    []model.KV{{Key: "Content-Type", Value: "application/zip"}},
			Body:       []byte("zip-bytes"),
		}, nil
	}
	h := newHarness(t, svc)
	tab := h.App.Active()
	tab.Request.URL = "http://127.0.0.1:8080/files/archive.zip"
	requestRepaint(h)

	if err := h.D.QueueSaveFile("", app.ErrCanceled); err != nil {
		t.Fatal(err)
	}
	h.click(h.App.S.Request.Send)
	h.waitFor("response", func() bool { return !tab.Sending && tab.Response != nil })
	h.click(h.App.S.Response.Download)

	h.waitFor("save dialog canceled after response", func() bool {
		opts, ok := h.D.LastSaveFileRequest()
		return ok && opts.SuggestedName == "archive.zip"
	})
	if tab.Response == nil || string(tab.Response.Body) != "zip-bytes" {
		t.Fatalf("response not preserved after cancel: %+v", tab.Response)
	}
	if h.App.requestTab(tab).writeJob != nil {
		t.Fatal("canceled download started a write job")
	}
}

func TestLargeDownloadConfirmationProgressAndCompletion(t *testing.T) {
	for _, settings := range []model.Settings{{Language: "zh", Theme: "light"}, {Language: "en", Theme: "dark"}} {
		t.Run(settings.Language, func(t *testing.T) {
			body := bytes.Repeat([]byte("x"), 12<<20)
			proceed := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", fmt.Sprint(len(body)))
				w.Header().Set("Content-Disposition", `attachment; filename="large.bin"`)
				w.Header().Set("Content-Type", "application/octet-stream")
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				select {
				case <-proceed:
					_, _ = w.Write(body)
				case <-r.Context().Done():
				}
			}))
			t.Cleanup(server.Close)
			svc := fake.New()
			svc.Requests = requestservice.New()
			h := newHarness(t, svc)
			h.App.ApplySettings(settings)
			tab := h.App.Active()
			tab.Request.URL = server.URL
			requestRepaint(h)
			h.click(h.App.S.Request.Send)
			h.waitFor("large file confirmation", func() bool { return h.shows(h.App.S.Response.LargeDownload) })
			if !tab.Sending || tab.Response != nil {
				t.Fatal("request completed before confirmation")
			}
			if _, ok := h.D.LastSaveFileRequest(); ok {
				t.Fatal("save dialog opened before confirmation")
			}
			path := filepath.Join(t.TempDir(), "large.bin")
			if err := h.D.QueueSaveFile(path, nil); err != nil {
				t.Fatal(err)
			}
			h.click(h.App.S.Response.DownloadConfirm)
			h.waitFor("download progress", func() bool { return h.shows(h.App.S.Response.DownloadProgress) })
			s := h.App.requestTab(tab).transfer
			if !s.view.active || s.view.progress.Total != int64(len(body)) || s.view.progress.Received != 0 {
				t.Fatalf("initial progress = %+v", s.view)
			}
			opts, _ := h.D.LastSaveFileRequest()
			if opts.SuggestedName != "large.bin" {
				t.Fatalf("suggested filename = %q", opts.SuggestedName)
			}
			h.App.NewTab()
			requestRepaint(h)
			close(proceed)
			h.waitFor("download while visiting another tab", func() bool { return !tab.Sending && tab.Response != nil })
			h.App.active = 0
			requestRepaint(h)
			if !h.shows(h.App.S.Response.DownloadComplete) || !h.shows(path) || len(tab.Response.Body) != 0 || tab.Response.DownloadedFile != path {
				t.Fatalf("missing downloaded response: %+v", tab.Response)
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, body) {
				t.Fatalf("saved file: size=%d error=%v", len(got), err)
			}
			for _, label := range h.hitLabels() {
				if label == h.App.S.Response.Copy || label == h.App.S.Response.Download {
					t.Fatalf("streamed file offered empty-body action %q", label)
				}
			}
		})
	}
}

func TestLargeDownloadDeclinePickCancelAndTransferCancel(t *testing.T) {
	for _, phase := range []string{"decline", "picker", "transfer"} {
		t.Run(phase, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", fmt.Sprint(12<<20))
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
			t.Cleanup(server.Close)
			svc := fake.New()
			svc.Requests = requestservice.New()
			h := newHarness(t, svc)
			tab := h.App.Active()
			tab.Request.URL = server.URL
			requestRepaint(h)
			h.click(h.App.S.Request.Send)
			h.waitFor("confirmation", func() bool { return h.shows(h.App.S.Response.LargeDownload) })
			dir := t.TempDir()
			if phase == "decline" {
				h.click(h.App.S.Request.Cancel)
			} else {
				path, err := filepath.Join(dir, "large.bin"), error(nil)
				if phase == "picker" {
					path, err = "", app.ErrCanceled
				}
				if err := h.D.QueueSaveFile(path, err); err != nil {
					t.Fatal(err)
				}
				h.click(h.App.S.Response.DownloadConfirm)
				if phase == "transfer" {
					h.waitFor("download progress", func() bool { return h.shows(h.App.S.Response.DownloadProgress) })
					h.click(h.App.S.Request.Cancel)
				}
			}
			h.waitFor("canceled download", func() bool { return !tab.Sending })
			if !h.shows(h.App.S.Response.Canceled) {
				t.Fatalf("missing canceled state: err=%q detail=%q labels=%v", tab.Err, tab.ErrDetail, h.D.Snapshot().Labels)
			}
			h.waitFor("partial file cleanup", func() bool {
				files, err := os.ReadDir(dir)
				return err == nil && len(files) == 0
			})
			if tab.Response != nil {
				t.Fatal("cancellation installed a downloaded response")
			}
		})
	}
}

func TestLargeDownloadUnknownSizeShowsIndeterminateProgress(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		_, _ = w.Write(make([]byte, requestservice.DefaultMaxBodyBytes+1))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	svc := fake.New()
	svc.Requests = requestservice.New()
	h := newHarness(t, svc)
	tab := h.App.Active()
	tab.Request.URL = server.URL
	requestRepaint(h)
	h.click(h.App.S.Request.Send)
	h.waitFor("unknown size confirmation", func() bool { return h.shows(h.App.S.Response.LargeDownload) })
	if h.App.requestTab(tab).transfer.view.progress.Total != -1 {
		t.Fatal("unknown response invented a total size")
	}
	path := filepath.Join(t.TempDir(), "unknown.bin")
	if err := h.D.QueueSaveFile(path, nil); err != nil {
		t.Fatal(err)
	}
	h.click(h.App.S.Response.DownloadConfirm)
	h.waitFor("unknown size progress", func() bool { return h.shows(h.App.S.Response.DownloadProgress) })
	if h.shows("100%") {
		t.Fatal("unknown size response invented a percentage")
	}
	h.click(h.App.S.Request.Cancel)
	h.waitFor("cancel", func() bool { return !tab.Sending })
}
