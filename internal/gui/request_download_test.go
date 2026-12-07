package gui

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/service/fake"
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
