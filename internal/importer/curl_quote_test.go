package importer

import (
	"strings"
	"testing"

	"github.com/apix/apix/internal/model"
)

func TestCurlExtraOpeningQuoteStillImports(t *testing.T) {
	cmd := "curl --url ''https://api.example.test:38886/v1/records/search' \\\n" +
		"  -H 'Accept: application/json, text/plain, */*' \\\n" +
		"  -H 'Accept-Language: zh-CN,zh;q=0.9' \\\n" +
		"  -H 'Connection: keep-alive' \\\n" +
		"  -H 'Content-Type: application/json' \\\n" +
		"  -H 'Origin: http://192.0.2.10:10916' \\\n" +
		"  -H 'Referer: http://192.0.2.10:10916/' \\\n" +
		"  -H 'User-Agent: Mozilla/5.0' \\\n" +
		"  -H 'X-Access-Token: example-header-token' \\\n" +
		"  --data-raw '{\"recordId\":\"example-record-id\"}' \\\n" +
		"  --insecure"
	r, err := Curl(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != model.MethodPost {
		t.Fatalf("method = %s", r.Method)
	}
	if r.URL != "https://api.example.test:38886/v1/records/search" {
		t.Fatalf("url = %s", r.URL)
	}
	if r.Body.Mode != model.BodyJSON || !strings.Contains(r.Body.Text, "example-record-id") {
		t.Fatalf("body = %#v", r.Body)
	}
	if r.Options.VerifyTLS != model.ToggleOff {
		t.Fatalf("tls = %s", r.Options.VerifyTLS)
	}
	if len(r.Headers) != 8 {
		t.Fatalf("headers = %#v", r.Headers)
	}
}

func TestCurlChromeCopyWithCookieAndDataRaw(t *testing.T) {
	cmd := "curl --url 'https://api.example.test:38886/v1/reports/sections' \\\n" +
		"  -H 'accept: application/json, text/plain, */*' \\\n" +
		"  -H 'accept-language: zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7,zh-TW;q=0.6' \\\n" +
		"  -H 'content-type: application/json' \\\n" +
		"  -b 'X-Access-Token=example-access-cookie; token=example-session-cookie' \\\n" +
		"  -H 'origin: https://api.example.test:38886' \\\n" +
		"  -H 'priority: u=1, i' \\\n" +
		"  -H 'referer: https://api.example.test:38886/dashboard/?view=reports' \\\n" +
		"  -H 'sec-ch-ua: \"Chromium\";v=\"158\", \"Not.A/Brand\";v=\"24\", \"Google Chrome\";v=\"158\"' \\\n" +
		"  -H 'sec-ch-ua-mobile: ?0' \\\n" +
		"  -H 'sec-ch-ua-platform: \"Windows\"' \\\n" +
		"  -H 'sec-fetch-dest: empty' \\\n" +
		"  -H 'sec-fetch-mode: cors' \\\n" +
		"  -H 'sec-fetch-site: same-origin' \\\n" +
		"  -H 'user-agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.0.0 Safari/537.36' \\\n" +
		"  -H 'x-access-token: example-header-token' \\\n" +
		"  --data-raw '{\"orgCode\":\"example-org\",\"departCode\":\"example-department\"}'"
	r, err := Curl(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != model.MethodPost || r.Body.Mode != model.BodyJSON || !strings.Contains(r.Body.Text, "departCode") {
		t.Fatalf("request = method %s body %#v", r.Method, r.Body)
	}
	if r.URL != "https://api.example.test:38886/v1/reports/sections" {
		t.Fatalf("url = %s", r.URL)
	}
	foundCookie := false
	for _, h := range r.Headers {
		if strings.EqualFold(h.Key, "Cookie") && strings.Contains(h.Value, "token=") {
			foundCookie = true
		}
	}
	if !foundCookie {
		t.Fatalf("headers = %#v", r.Headers)
	}
	parsed, err := ParseWithOptions(cmd, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Warnings) > 0 {
		t.Fatalf("warnings: %+v", parsed.Warnings)
	}
	crlf := strings.ReplaceAll(cmd, "\n", "\r\n")
	got, err := Curl(crlf)
	if err != nil {
		t.Fatalf("crlf curl: %v", err)
	}
	if got.URL != r.URL || !strings.Contains(got.Body.Text, "departCode") {
		t.Fatalf("crlf request = %#v", got)
	}
}

func TestChromeCmdCopyWithCookieAndJSONBody(t *testing.T) {
	url := "https://api.example.test:38886/v1/reports/sections"
	parts := []string{
		"--url " + chromeWinEscape(url),
		"-H " + chromeWinEscape("accept: application/json, text/plain, */*"),
		"-H " + chromeWinEscape("content-type: application/json"),
		"-b " + chromeWinEscape("X-Access-Token=example-access-cookie; token=example-session-cookie"),
		"-H " + chromeWinEscape(`sec-ch-ua: "Chromium";v="158", "Not.A/Brand";v="24", "Google Chrome";v="158"`),
		"-H " + chromeWinEscape("sec-ch-ua-mobile: ?0"),
		"-H " + chromeWinEscape("priority: u=1, i"),
		"-H " + chromeWinEscape("user-agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"),
		"--data-raw " + chromeWinEscape(`{"orgCode":"example-org","departCode":"example-department"}`),
	}
	cmd := "curl " + strings.Join(parts, " ^\n  ")
	r, err := Curl(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != model.MethodPost || r.URL != url || r.Body.Mode != model.BodyJSON || !strings.Contains(r.Body.Text, `"departCode":"example-department"`) {
		t.Fatalf("request = method %s url %s body %#v", r.Method, r.URL, r.Body)
	}
	found := false
	for _, h := range r.Headers {
		if strings.EqualFold(h.Key, "Cookie") && strings.Contains(h.Value, "token=example-session-cookie") {
			found = true
		}
		if strings.EqualFold(h.Key, "sec-ch-ua") && !strings.Contains(h.Value, `"Chromium"`) {
			t.Fatalf("sec-ch-ua = %q", h.Value)
		}
	}
	if !found {
		t.Fatalf("headers = %#v", r.Headers)
	}
}

// chromeWinEscape matches Chrome DevTools escapeStringWin: wrap in ^"..."^ and
// caret-escape characters cmd and the C runtime would otherwise consume.
func chromeWinEscape(str string) string {
	var b strings.Builder
	b.WriteString("^\"")
	for _, r := range strings.ReplaceAll(strings.ReplaceAll(str, "\\", "\\\\"), "\"", "\\\"") {
		if !chromeWinSafe(r) {
			b.WriteByte('^')
		}
		b.WriteRune(r)
	}
	b.WriteString("^\"")
	return b.String()
}

func chromeWinSafe(r rune) bool {
	if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == ' ' {
		return true
	}
	return strings.ContainsRune("_-:=+~'/.,?;*", r)
}

func TestCurlDropsChatAroundTheCommand(t *testing.T) {
	text := "示例请求使用 orgCode 和 departCode:\n" +
		"curl --url 'https://example.test/sections' \\\n" +
		"  -H 'content-type: application/json' \\\n" +
		"  -b 'X-Access-Token=example-access-cookie; token=example-session-cookie' \\\n" +
		"  --data-raw '{\"orgCode\":\"example-org\",\"departCode\":\"example-department\"}'\n" +
		"示例接口返回错误\n"
	r, err := Curl(text)
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != model.MethodPost || r.URL != "https://example.test/sections" || r.Body.Mode != model.BodyJSON || !strings.Contains(r.Body.Text, `"departCode":"example-department"`) {
		t.Fatalf("request = method %s url %s body %#v", r.Method, r.URL, r.Body)
	}
	found := false
	for _, h := range r.Headers {
		if strings.EqualFold(h.Key, "Cookie") && strings.Contains(h.Value, "token=example-session-cookie") {
			found = true
		}
	}
	if !found {
		t.Fatalf("headers = %#v", r.Headers)
	}
	if _, err := Curl("curl https://example.test ; echo hi"); err == nil {
		t.Fatal("shell operator was kept as part of a cleaned command")
	}
	if _, err := Curl("curl is a command line tool"); err == nil {
		t.Fatal("prose was imported as curl")
	}
	sameLine := "curl --url 'https://example.test/detail' -X POST -H 'Content-Length: 0' --insecure 示例接口返回错误"
	r, err = Curl(sameLine)
	if err != nil || r.Method != model.MethodPost || r.URL != "https://example.test/detail" || r.Options.VerifyTLS != model.ToggleOff {
		t.Fatalf("same-line chat = method %s url %s tls %s err %v", r.Method, r.URL, r.Options.VerifyTLS, err)
	}
}

func TestCurlBalancedEmptyQuoteIsNotRepaired(t *testing.T) {
	r, err := Curl(`curl ''https://example.test/health''`)
	if err != nil {
		t.Fatal(err)
	}
	if r.URL != "https://example.test/health" {
		t.Fatalf("url = %s", r.URL)
	}
}
