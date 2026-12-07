package script

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/apix/apix/internal/model"
)

const (
	// MaxSubRequests bounds pm.sendRequest calls per script execution.
	MaxSubRequests = 10
	// MaxSubRequestBodyBytes caps sub-request response body size.
	MaxSubRequestBodyBytes = 2 << 20
	// DefaultSubRequestTimeout bounds a single pm.sendRequest call.
	DefaultSubRequestTimeout = 5 * time.Second
)

// SubRequestSender executes bounded HTTP sub-requests initiated by pm.sendRequest.
type SubRequestSender func(ctx context.Context, req model.Request) (model.Response, error)

func defaultSubRequestSend(ctx context.Context, req model.Request) (model.Response, error) {
	if err := ctx.Err(); err != nil {
		return model.Response{}, err
	}
	rawURL := strings.TrimSpace(req.URL)
	if rawURL == "" {
		return model.Response{}, errors.New("sendRequest: URL is empty")
	}
	if !strings.Contains(rawURL, "://") {
		rawURL = "http://" + rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return model.Response{}, fmt.Errorf("sendRequest: invalid HTTP URL %q", req.URL)
	}
	method := strings.ToUpper(strings.TrimSpace(string(req.Method)))
	if method == "" {
		method = http.MethodGet
	}

	var bodyReader io.Reader
	var contentType string
	switch req.Body.Mode {
	case model.BodyRaw, model.BodyJSON:
		bodyReader = strings.NewReader(req.Body.Text)
		if req.Body.Mode == model.BodyJSON {
			contentType = "application/json"
		} else if req.Body.ContentType != "" {
			contentType = req.Body.ContentType
		}
	case model.BodyURLEncoded:
		vals := make(url.Values)
		for _, kv := range req.Body.URLEncoded {
			if !kv.Disabled && kv.Key != "" {
				vals.Add(kv.Key, kv.Value)
			}
		}
		bodyReader = strings.NewReader(vals.Encode())
		contentType = "application/x-www-form-urlencoded"
	case model.BodyFormData:
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for _, f := range req.Body.Form {
			if !f.Disabled && f.Key != "" {
				_ = w.WriteField(f.Key, f.Value)
			}
		}
		_ = w.Close()
		bodyReader = &buf
		contentType = w.FormDataContentType()
	}

	httpReq, err := http.NewRequestWithContext(ctx, method, u.String(), bodyReader)
	if err != nil {
		return model.Response{}, err
	}
	for _, h := range req.Headers {
		if !h.Disabled && h.Key != "" {
			httpReq.Header.Add(h.Key, h.Value)
		}
	}
	if contentType != "" && httpReq.Header.Get("Content-Type") == "" {
		httpReq.Header.Set("Content-Type", contentType)
	}

	client := &http.Client{Timeout: DefaultSubRequestTimeout}
	start := time.Now()
	resp, err := client.Do(httpReq)
	if err != nil {
		return model.Response{}, err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, MaxSubRequestBodyBytes))
	if err != nil {
		return model.Response{}, err
	}
	dur := max(time.Since(start), time.Nanosecond)
	var headers []model.KV
	for k, vals := range resp.Header {
		for _, v := range vals {
			headers = append(headers, model.KV{Key: k, Value: v})
		}
	}
	return model.Response{
		StatusCode: resp.StatusCode,
		Status:     resp.Status,
		Proto:      resp.Proto,
		Headers:    headers,
		Body:       bodyBytes,
		Size:       int64(len(bodyBytes)),
		Duration:   dur,
		URL:        resp.Request.URL.String(),
	}, nil
}
