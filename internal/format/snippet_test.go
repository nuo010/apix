package format

import (
	"strings"
	"testing"
)

func TestTokenizeCurlHighlightsFlagsStringsAndJSON(t *testing.T) {
	source := "curl --location 'http://127.0.0.1/start' \\\n" +
		"--header 'Token: secret' \\\n" +
		"--data '{\n" +
		"  \"processType\": \"ASK_FOR_LEAVE\"\n" +
		"}'"
	lines := strings.Split(source, "\n")
	tokens := TokenizeSnippet("cURL", source)
	if kind := kindAt(lines[0], tokens[0], "--location"); kind != Literal {
		t.Fatalf("--location kind = %v", kind)
	}
	if kind := kindAt(lines[0], tokens[0], "http://127.0.0.1/start"); kind != String {
		t.Fatalf("url kind = %v", kind)
	}
	if kind := kindAt(lines[1], tokens[1], "--header"); kind != Literal {
		t.Fatalf("--header kind = %v", kind)
	}
	if kind := kindAt(lines[3], tokens[3], "processType"); kind != Key {
		t.Fatalf("json key kind = %v", kind)
	}
	if kind := kindAt(lines[3], tokens[3], "ASK_FOR_LEAVE"); kind != String {
		t.Fatalf("json value kind = %v", kind)
	}
}

func TestTokenizeGoHighlightsKeywordsAndStrings(t *testing.T) {
	line := "if err != nil {"
	tokens := TokenizeSnippet("Go", line)[0]
	if kind := kindAt(line, tokens, "if"); kind != Literal {
		t.Fatalf("if kind = %v", kind)
	}
	call := "req.Header.Set(\"Accept\", \"application/json\")"
	tokens = TokenizeSnippet("Go", call)[0]
	if kind := kindAt(call, tokens, "Accept"); kind != String {
		t.Fatalf("string kind = %v", kind)
	}
}

func kindAt(line string, tokens []Token, text string) TokenKind {
	start := strings.Index(line, text)
	if start < 0 {
		return Plain
	}
	end := start + len(text)
	for _, token := range tokens {
		if token.Start <= start && token.End >= end {
			return token.Kind
		}
	}
	return Plain
}
