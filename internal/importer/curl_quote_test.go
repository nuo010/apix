package importer

import (
	"strings"
	"testing"

	"github.com/apix/apix/internal/model"
)

func TestCurlExtraOpeningQuoteStillImports(t *testing.T) {
	cmd := "curl --url ''https://gzjtcloud.com:38886/scheduling/cloudRoad/patrolItem/searchList' \\\n" +
		"  -H 'Accept: application/json, text/plain, */*' \\\n" +
		"  -H 'Accept-Language: zh-CN,zh;q=0.9' \\\n" +
		"  -H 'Connection: keep-alive' \\\n" +
		"  -H 'Content-Type: application/json' \\\n" +
		"  -H 'Origin: http://10.44.111.136:10916' \\\n" +
		"  -H 'Referer: http://10.44.111.136:10916/' \\\n" +
		"  -H 'User-Agent: Mozilla/5.0' \\\n" +
		"  -H 'X-Access-Token: 6e718833-ec41-476d-bd70-34bb961fa9cd' \\\n" +
		"  --data-raw '{\"patrolRecordId\":\"02dd6ce01ae8419c97ed0970f3288a07\"}' \\\n" +
		"  --insecure"
	r, err := Curl(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != model.MethodPost {
		t.Fatalf("method = %s", r.Method)
	}
	if r.URL != "https://gzjtcloud.com:38886/scheduling/cloudRoad/patrolItem/searchList" {
		t.Fatalf("url = %s", r.URL)
	}
	if r.Body.Mode != model.BodyJSON || !strings.Contains(r.Body.Text, "02dd6ce01ae8419c97ed0970f3288a07") {
		t.Fatalf("body = %#v", r.Body)
	}
	if r.Options.VerifyTLS != model.ToggleOff {
		t.Fatalf("tls = %s", r.Options.VerifyTLS)
	}
	if len(r.Headers) != 8 {
		t.Fatalf("headers = %#v", r.Headers)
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
