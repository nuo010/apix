package format

import (
	"strings"
	"testing"
)

func TestPrettyXMLPreservesNamespacesAttributesAndLeafText(t *testing.T) {
	input := []byte("<?xml version=\"1.0\"?>\n<response><message>你好，apix</message></response>")
	want := "<?xml version=\"1.0\"?>\n<response>\n  <message>你好，apix</message>\n</response>"
	got, err := PrettyXML(input)
	if err != nil || got != want {
		t.Fatalf("PrettyXML = %q, %v; want %q", got, err, want)
	}
	stable, err := PrettyXML([]byte(got))
	if err != nil || stable != got {
		t.Fatalf("formatting twice changed result: %q, %v", stable, err)
	}

	soap := []byte(`<?xml version="1.0" encoding="UTF-8"?><!-- note --><soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><GetUser id="42"><Name>Alice &amp; Bob</Name><Empty/></GetUser></soap:Body></soap:Envelope>`)
	wantSoap := strings.Join([]string{
		`<?xml version="1.0" encoding="UTF-8"?>`,
		`<!-- note -->`,
		`<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/">`,
		`  <soap:Body>`,
		`    <GetUser id="42">`,
		`      <Name>Alice &amp; Bob</Name>`,
		`      <Empty/>`,
		`    </GetUser>`,
		`  </soap:Body>`,
		`</soap:Envelope>`,
	}, "\n")
	gotSoap, err := PrettyXML(soap)
	if err != nil || gotSoap != wantSoap {
		t.Fatalf("PrettyXML(soap) =\n%s\nerr=%v\nwant:\n%s", gotSoap, err, wantSoap)
	}
	stableSoap, err := PrettyXML([]byte(gotSoap))
	if err != nil || stableSoap != gotSoap {
		t.Fatalf("formatting soap twice changed result:\n%s\nerr=%v", stableSoap, err)
	}
}

func TestPrettyXMLRejectsInvalidInput(t *testing.T) {
	for _, input := range []string{
		"",
		"   ",
		"<unclosed>",
		"<a></b>",
		"<a/><b/>",
		"hello <a/>",
		`{"json": true}`,
		"plain text",
	} {
		t.Run(input, func(t *testing.T) {
			if _, err := PrettyXML([]byte(input)); err == nil {
				t.Fatalf("expected invalid XML error for %q", input)
			}
		})
	}
}

func TestIsXML(t *testing.T) {
	for _, tt := range []struct {
		name, contentType, body string
		want                    bool
	}{
		{"application/xml", "application/xml; charset=utf-8", "incomplete", true},
		{"text/xml", "text/xml", "<a/>", true},
		{"soap+xml", "application/soap+xml", "<soap:Envelope/>", true},
		{"svg+xml", "image/svg+xml", "<svg/>", true},
		{"case", "Application/XML", "", true},
		{"html excluded", "text/html; charset=utf-8", "<html><body>hi</body></html>", false},
		{"sniff plain", "text/plain", `<?xml version="1.0"?><response><message>hi</message></response>`, true},
		{"sniff missing type", "", "<root><item>1</item></root>", true},
		{"json not xml", "application/json", `{"a":1}`, false},
		{"empty", "", "", false},
		{"incomplete sniff", "", "<root>", false},
		{"plain text", "text/plain", "hello world", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsXML(tt.contentType, []byte(tt.body)); got != tt.want {
				t.Fatalf("IsXML(%q, %q) = %v, want %v", tt.contentType, tt.body, got, tt.want)
			}
		})
	}
}

func TestTokenizeXMLCoversAllBytesAndKinds(t *testing.T) {
	source := strings.Join([]string{
		`<?xml version="1.0" encoding="UTF-8"?>`,
		`<!DOCTYPE response>`,
		`<!-- multi-line`,
		`comment -->`,
		`<response id="1" lang='zh'>`,
		`  <message>你好 &amp; apix</message>`,
		`  <raw><![CDATA[a < b]]></raw>`,
		`</response>`,
	}, "\n")
	lines := strings.Split(source, "\n")
	tokens := TokenizeXML(source)
	if len(tokens) != len(lines) {
		t.Fatalf("len(tokens) = %d, want %d", len(tokens), len(lines))
	}
	seen := make(map[string]TokenKind)
	for i, line := range tokens {
		end := 0
		for _, tok := range line {
			if tok.Start != end || tok.End > len(lines[i]) || tok.End <= tok.Start {
				t.Fatalf("tokens do not preserve source line %d (%q): %+v", i, lines[i], line)
			}
			seen[lines[i][tok.Start:tok.End]] = tok.Kind
			end = tok.End
		}
		if end != len(lines[i]) {
			t.Fatalf("tokens omitted bytes in line %d (%q)", i, lines[i])
		}
	}
	for value, kind := range map[string]TokenKind{
		"<?":                  Punctuation,
		"xml":                 Key,
		"version":             Number,
		`"1.0"`:               String,
		"?>":                  Punctuation,
		"<!DOCTYPE response>": Literal,
		"<!-- multi-line":     Comment,
		"comment -->":         Comment,
		"response":            Key,
		"id":                  Number,
		`"1"`:                 String,
		`'zh'`:                String,
		"message":             Key,
		"&amp;":               Literal,
		"<![CDATA[a < b]]>":   Literal,
		"</":                  Punctuation,
	} {
		if got, ok := seen[value]; !ok || got != kind {
			t.Errorf("%q token = %v (present %v), want %v", value, got, ok, kind)
		}
	}
}

func TestTokenizeXMLInvalidFallsBackToPlain(t *testing.T) {
	for _, source := range []string{"<broken", "<a></b>", "plain text", ""} {
		for _, line := range TokenizeXML(source) {
			for _, tok := range line {
				if tok.Kind != Plain {
					t.Errorf("invalid XML %q received syntax colors: %+v", source, tok)
				}
			}
		}
	}
}

func TestTokenizeXMLDraftHighlightsIncompleteXML(t *testing.T) {
	source := "<soap:Envelope\n  xmlns:soap=\"http://example.com\">\n  <item id=\"1"
	lines := strings.Split(source, "\n")
	tokens := TokenizeXMLDraft(source)
	seen := make(map[string]TokenKind)
	for i, line := range tokens {
		end := 0
		for _, tok := range line {
			if tok.Start != end || tok.End > len(lines[i]) || tok.End <= tok.Start {
				t.Fatalf("draft token %+v does not match line %q", tok, lines[i])
			}
			seen[lines[i][tok.Start:tok.End]] = tok.Kind
			end = tok.End
		}
		if end != len(lines[i]) {
			t.Fatalf("draft tokens omitted bytes in line %q", lines[i])
		}
	}
	for value, kind := range map[string]TokenKind{
		"soap:Envelope":        Key,
		"xmlns:soap":           Number,
		`"http://example.com"`: String,
		"item":                 Key,
		"id":                   Number,
		`"1`:                   String,
	} {
		if got, ok := seen[value]; !ok || got != kind {
			t.Errorf("draft %q token = %v (present %v), want %v", value, got, ok, kind)
		}
	}
}
