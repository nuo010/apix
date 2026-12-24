package format

import (
	"strings"
	"testing"
)

func TestHexDumpAndBase64(t *testing.T) {
	dump := HexDump([]byte("hello"))
	if !strings.Contains(dump, "68 65 6c 6c 6f") || !strings.Contains(dump, "hello") {
		t.Fatalf("hex dump = %q", dump)
	}
	encoded := Base64Text([]byte("plain"))
	if encoded != "cGxhaW4=" {
		t.Fatalf("base64 = %q", encoded)
	}
}

func TestBodyLanguageTokens(t *testing.T) {
	htmlLine := `<h1 class="title">Hi</h1>`
	html := TokenizeHTML(htmlLine)
	if kindAt(htmlLine, html[0], "h1") != Key || kindAt(htmlLine, html[0], `"title"`) != String {
		t.Fatalf("html tokens = %#v", html)
	}
	yamlLines := []string{"name: apix", "enabled: true", "# note"}
	yaml := TokenizeYAML(strings.Join(yamlLines, "\n"))
	if kindAt(yamlLines[0], yaml[0], "name") != Key || kindAt(yamlLines[1], yaml[1], "true") != Literal || kindAt(yamlLines[2], yaml[2], "# note") != Comment {
		t.Fatalf("yaml tokens = %#v", yaml)
	}
	jsLine := "const n = 1;"
	js := TokenizeJavaScript(jsLine)
	if kindAt(jsLine, js[0], "const") != Literal {
		t.Fatalf("js tokens = %#v", js)
	}
	mdLines := []string{"# Title", "`code`"}
	md := TokenizeMarkdown(strings.Join(mdLines, "\n"))
	if kindAt(mdLines[0], md[0], "# Title") != Literal || kindAt(mdLines[1], md[1], "`code`") != String {
		t.Fatalf("markdown tokens = %#v", md)
	}
}
