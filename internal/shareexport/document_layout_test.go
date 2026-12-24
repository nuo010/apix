package shareexport

import (
	"strings"
	"testing"

	"github.com/apix/apix/internal/i18n"
	"github.com/apix/apix/internal/model"
)

func TestDocumentReadableLayout(t *testing.T) {
	col := documentFixture()
	p := documentMustBuild(t, col, DocumentOptions{Language: i18n.En})
	s := string(p.Data)
	for _, want := range []string{"position:sticky", "section:target>.endpoint", "grid-template-columns:", "PingFang SC", "scope=\"col\"", "<details>", "<summary>Review before sharing", "API REFERENCE", "@page{size:A4", "overflow-wrap:anywhere"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing readable HTML layout %q", want)
		}
	}
	if strings.Index(s, "<footer>") > strings.Index(s, i18n.DocumentExportFor(i18n.En).Privacy) {
		t.Fatal("privacy warning dominates the document header")
	}
	p = documentMustBuild(t, col, DocumentOptions{Format: DocumentMarkdown, Language: i18n.En})
	s = string(p.Data)
	for _, want := range []string{"> **apix", "---\n\n<a id=", "```json\n", "```bash\n", "| :--- |", "## Review before sharing"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing structured Markdown %q", want)
		}
	}
	if strings.Contains(s, "####") {
		t.Fatal("nested folders made request details into unreadable small headings")
	}
}

func TestDocumentOmitsEmptyBodySections(t *testing.T) {
	col := documentOne(model.Request{Method: model.MethodGet, URL: "{{base}}/health"})
	for _, format := range []DocumentFormat{DocumentHTML, DocumentMarkdown} {
		p := documentMustBuild(t, col, DocumentOptions{Format: format, Language: i18n.En})
		if strings.Contains(string(p.Data), "Request body") || strings.Contains(string(p.Data), "Body mode") {
			t.Fatal("empty body created a redundant section")
		}
	}
}
