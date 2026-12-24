package request

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/apix/apix/internal/model"
)

type DownloadProgress struct {
	Received int64
	Total    int64
}

type DownloadObserver struct {
	Confirm  func(context.Context, model.Response, int64) (string, error)
	Progress func(DownloadProgress)
}

type downloadObserverKey struct{}

func WithDownloadObserver(ctx context.Context, observer DownloadObserver) context.Context {
	return context.WithValue(ctx, downloadObserverKey{}, observer)
}

func readDownloadResponse(ctx context.Context, resp *http.Response, limit, cap int64, observer DownloadObserver) ([]byte, int64, string, error) {
	if resp.Request.Method == http.MethodHead || resp.Body == http.NoBody {
		return nil, 0, "", nil
	}
	var prefix []byte
	if resp.ContentLength <= DefaultMaxBodyBytes {
		probe := int64(DefaultMaxBodyBytes + 1)
		if cap > 0 {
			probe = min(probe, cap+1)
		}
		var err error
		prefix, err = io.ReadAll(io.LimitReader(resp.Body, probe))
		if err != nil {
			return prefix[:min(int64(len(prefix)), limit)], int64(len(prefix)), "", err
		}
		if len(prefix) <= DefaultMaxBodyBytes {
			return prefix[:min(int64(len(prefix)), limit)], int64(len(prefix)), "", nil
		}
	}
	metadata := model.Response{
		StatusCode: resp.StatusCode, Status: resp.Status, Proto: resp.Proto,
		Headers: responseHeaders(resp.Header), URL: resp.Request.URL.String(),
	}
	path, err := observer.Confirm(ctx, metadata, resp.ContentLength)
	if err != nil {
		return nil, int64(len(prefix)), "", err
	}
	if path == "" {
		return nil, int64(len(prefix)), "", context.Canceled
	}
	size, err := streamDownload(ctx, path, prefix, resp.Body, resp.ContentLength, observer.Progress)
	if err != nil {
		return nil, size, "", err
	}
	return nil, size, path, nil
}

func streamDownload(ctx context.Context, path string, prefix []byte, reader io.Reader, total int64, progress func(DownloadProgress)) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".apix-download-*")
	if err != nil {
		return 0, err
	}
	temp := file.Name()
	defer os.Remove(temp)
	defer file.Close()
	writer := &downloadWriter{ctx: ctx, file: file, total: total, progress: progress}
	writer.publish()
	if _, err = writer.Write(prefix); err == nil {
		_, err = io.CopyBuffer(writer, reader, make([]byte, 64<<10))
	}
	if err = errors.Join(err, file.Close(), ctx.Err()); err != nil {
		return writer.received, err
	}
	if err = os.Rename(temp, path); err != nil {
		return writer.received, err
	}
	writer.publish()
	return writer.received, nil
}

type downloadWriter struct {
	ctx      context.Context
	file     *os.File
	total    int64
	received int64
	last     time.Time
	progress func(DownloadProgress)
}

func (w *downloadWriter) publish() {
	if w.progress != nil {
		w.progress(DownloadProgress{Received: w.received, Total: w.total})
	}
	w.last = time.Now()
}

func (w *downloadWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := w.file.Write(p)
	w.received += int64(n)
	if time.Since(w.last) >= 100*time.Millisecond {
		w.publish()
	}
	return n, err
}
