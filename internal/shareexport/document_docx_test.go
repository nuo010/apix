package shareexport

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/apix/apix/internal/i18n"
)

func documentDOCXFixture(lang i18n.Lang) documentView {
	l := i18n.DocumentExportFor(lang)
	return documentView{
		L: l, Name: `用户 API <参考> & "指南"`, Date: "2031-04-23", Notes: "概览说明\n  第二行保留空格", Variables: []string{"{{host}}", "用户标识 & <id>"}, Counts: fmt.Sprintf(l.Counts, 3, 1),
		Entries: []documentEntry{
			{ID: "section-1", Name: "账户", Notes: "文件夹说明", Folder: true},
			{
				ID: "section-2", Name: "创建用户 <POST>", Depth: 1, Method: "POST", URL: "https://example.invalid/users?q={{name}}&limit=10", Authentication: "apikey (X-Ticket)", Origin: "继承自账户",
				Notes: "请求说明\n  缩进", ItemNotes: "条目说明 & <更多>",
				Query:    []documentRow{{Key: "name", Value: "{{name}}", Description: "名称 <名称>", State: l.Enabled}, {Key: "unused", Value: " disabled-value ", Description: "禁用参数", State: l.Disabled, Disabled: true}},
				Headers:  []documentRow{{Key: "X-Ticket", Value: "{{apiKey}}", Description: "头部说明", State: l.Enabled}},
				BodyMode: "json", ContentType: "application/json", Body: "{\n  \"用户\": \"Ada & <用户>\",\n\t\"ok\": true  \n}\n", Curl: "curl --request 'POST' \\\n  --url 'https://example.invalid/users?q={{name}}&limit=10'\n",
				Example: true, Status: 201, ExampleType: "application/json", ExampleBody: "{\n  \"id\": 42,\n  \"message\": \"已保存 & <示例>\"\n}\n",
			},
			{ID: "section-3", Name: "深层文件夹", Notes: "层级说明", Folder: true, Depth: 20},
			{ID: "section-4", Name: "上传", Depth: 21, Method: "POST", URL: "{{host}}/upload", Authentication: l.NoAuth, BodyMode: "form-data", ContentType: "multipart/form-data", Form: []documentRow{{Key: "file", Value: l.FileOmitted, Description: "文件说明", State: l.Enabled}, {Key: "notes", Value: "第一行\n\t第二行  ", Description: "表单说明", State: l.Disabled, Disabled: true}}},
			{ID: "section-5", Name: "无请求体", Depth: 0, Method: "GET", URL: "{{host}}/ping", Authentication: l.NoAuth, BodyMode: "none"},
		},
	}
}

func documentDOCXRender(t *testing.T, view documentView) []byte {
	t.Helper()
	out := &documentWriter{}
	if err := documentWriteDOCX(out, nil, view); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func documentDOCXParts(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{"[Content_Types].xml", "_rels/.rels", "docProps/core.xml", "docProps/app.xml", "word/styles.xml", "word/settings.xml", "word/_rels/document.xml.rels", "word/header1.xml", "word/footer1.xml", "word/document.xml"}
	var order []string
	parts := make(map[string][]byte)
	total := 0
	for _, f := range archive.File {
		order = append(order, f.Name)
		if f.Modified.Year() != 1980 || f.Modified.Month() != 1 || f.Modified.Day() != 1 || len(f.Extra) != 0 {
			t.Errorf("unstable timestamp: %s, %v, %x", f.Name, f.Modified, f.Extra)
		}
		if f.Method != zip.Deflate || f.UncompressedSize64 > maxOutput {
			t.Fatalf("invalid package member: %+v", f.FileHeader)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(io.LimitReader(r, maxOutput+1))
		closeErr := r.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("read %s: %v, close: %v", f.Name, err, closeErr)
		}
		if _, duplicate := parts[f.Name]; duplicate {
			t.Fatalf("duplicate member %s", f.Name)
		}
		parts[f.Name] = body
		total += len(body)
		decoder := xml.NewDecoder(bytes.NewReader(body))
		decoder.Strict = true
		for {
			token, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("invalid XML %s: %v", f.Name, err)
			}
			if _, ok := token.(xml.Directive); ok {
				t.Fatalf("unexpected XML directive in %s", f.Name)
			}
		}
	}
	if !reflect.DeepEqual(order, wantOrder) {
		t.Fatalf("package parts/order: %v", order)
	}
	if len(data) > maxOutput || total > maxOutput {
		t.Fatalf("unbounded package: zip=%d, xml=%d", len(data), total)
	}
	return parts
}

func documentDOCXParagraphs(t *testing.T, data []byte) []string {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var paragraphs []string
	var text strings.Builder
	inText := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return paragraphs
		}
		if err != nil {
			t.Fatal(err)
		}
		switch token := token.(type) {
		case xml.StartElement:
			if token.Name.Space != documentDOCXWordNS {
				continue
			}
			switch token.Name.Local {
			case "p":
				text.Reset()
			case "t":
				inText = true
			case "br":
				text.WriteByte('\n')
			case "tab":
				text.WriteByte('\t')
			}
		case xml.EndElement:
			if token.Name.Space == documentDOCXWordNS {
				if token.Name.Local == "t" {
					inText = false
				}
				if token.Name.Local == "p" {
					paragraphs = append(paragraphs, text.String())
				}
			}
		case xml.CharData:
			if inText {
				text.Write(token)
			}
		}
	}
}

type documentDOCXNode struct {
	Name     xml.Name
	Attrs    []xml.Attr
	Text     string
	Children []*documentDOCXNode
}

func documentDOCXTree(t *testing.T, data []byte) *documentDOCXNode {
	t.Helper()
	root := &documentDOCXNode{}
	stack := []*documentDOCXNode{root}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch token := token.(type) {
		case xml.StartElement:
			node := &documentDOCXNode{Name: token.Name, Attrs: token.Attr}
			parent := stack[len(stack)-1]
			parent.Children = append(parent.Children, node)
			stack = append(stack, node)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			stack[len(stack)-1].Text += string(token)
		}
	}
	return root
}

func (n *documentDOCXNode) attr(local string) string {
	for _, attr := range n.Attrs {
		if attr.Name.Space == documentDOCXWordNS && attr.Name.Local == local {
			return attr.Value
		}
	}
	return ""
}

func (n *documentDOCXNode) children(local string) []*documentDOCXNode {
	var nodes []*documentDOCXNode
	for _, child := range n.Children {
		if child.Name.Space == documentDOCXWordNS && child.Name.Local == local {
			nodes = append(nodes, child)
		}
	}
	return nodes
}

func (n *documentDOCXNode) find(local string) []*documentDOCXNode {
	var nodes []*documentDOCXNode
	if n.Name.Space == documentDOCXWordNS && n.Name.Local == local {
		nodes = append(nodes, n)
	}
	for _, child := range n.Children {
		nodes = append(nodes, child.find(local)...)
	}
	return nodes
}

func (n *documentDOCXNode) text() string {
	if n.Name.Space == documentDOCXWordNS {
		switch n.Name.Local {
		case "t":
			return n.Text
		case "br":
			return "\n"
		case "tab":
			return "\t"
		}
	}
	var text strings.Builder
	for _, child := range n.Children {
		text.WriteString(child.text())
	}
	return text.String()
}

func (n *documentDOCXNode) rows() [][]string {
	var rows [][]string
	for _, row := range n.children("tr") {
		var cells []string
		for _, cell := range row.children("tc") {
			cells = append(cells, cell.text())
		}
		rows = append(rows, cells)
	}
	return rows
}

func documentDOCXTables(root *documentDOCXNode, header []string) []*documentDOCXNode {
	var tables []*documentDOCXNode
	for _, table := range root.find("tbl") {
		rows := table.rows()
		if len(rows) > 0 && reflect.DeepEqual(rows[0], header) {
			tables = append(tables, table)
		}
	}
	return tables
}

func documentDOCXBookmarkedHeadings(t *testing.T, root *documentDOCXNode) map[int]string {
	t.Helper()
	headings := make(map[int]string)
	for _, p := range root.find("p") {
		for _, bookmark := range p.find("bookmarkStart") {
			id, err := strconv.Atoi(bookmark.attr("id"))
			if err != nil {
				t.Fatal(err)
			}
			if _, duplicate := headings[id]; duplicate {
				t.Fatalf("duplicate heading bookmark ID %d", id)
			}
			headings[id] = p.text()
		}
	}
	return headings
}

func TestDocumentDOCXContentAndEditableLayout(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			view := documentDOCXFixture(lang)
			data := documentDOCXRender(t, view)
			parts := documentDOCXParts(t, data)
			paragraphs := documentDOCXParagraphs(t, parts["word/document.xml"])
			text := strings.Join(paragraphs, "\n")
			wantDate := "二〇三一年四月"
			if lang == i18n.En {
				wantDate = view.Date
			}
			for _, want := range []string{fmt.Sprintf(view.L.WordTitle, view.Name), wantDate, view.Counts, view.L.Privacy, view.L.ExampleHelp, view.L.Introduction, view.L.Purpose, view.L.Scope, view.L.Interfaces, view.L.RequestHeaders, view.L.RequestParameters, view.L.ResponseParameters, view.L.RequestExample, view.L.ResponseExample, view.L.StatusCodes, view.Notes, view.L.Variables, view.Variables[0], view.Variables[1], view.L.NoExample, view.L.Disabled, "账户", "文件夹说明", "深层文件夹", "层级说明", "条目说明 & <更多>", "请求说明\n  缩进", "https://example.invalid/users?q={{name}}&limit=10", "apikey (X-Ticket) · 继承自账户", "名称 <名称>", "禁用参数", " disabled-value ", "X-Ticket", "{{apiKey}}", "头部说明", "multipart/form-data", "文件说明", view.L.FileOmitted, "表单说明", "201", "application/json"} {
				if !strings.Contains(text, want) {
					t.Errorf("missing %q", want)
				}
			}
			for _, want := range []string{view.Entries[1].Body, view.Entries[1].Curl, view.Entries[1].ExampleBody, view.Entries[3].Form[1].Value} {
				found := false
				for _, paragraph := range paragraphs {
					found = found || paragraph == want
				}
				if !found {
					t.Errorf("whitespace/code changed: %q", want)
				}
			}
			if !bytes.Equal(data, documentDOCXRender(t, view)) {
				t.Fatal("nondeterministic ZIP output")
			}
			body := string(parts["word/document.xml"])
			styles := string(parts["word/styles.xml"])
			for _, want := range []string{`w:headerReference`, `r:id="rIdHeader"`, `w:footerReference`, `r:id="rIdFooter"`, `w:tblLayout w:type="fixed"`, `w:tblW w:w="9746" w:type="dxa"`, `<w:tblHeader/>`, `xml:space="preserve"`, `w:pStyle w:val="Heading3"`} {
				if !strings.Contains(body, want) {
					t.Errorf("missing layout %q", want)
				}
			}
			for _, want := range []string{"Times New Roman", `w:val="000000"`, `w:color="212529"`, `w:styleId="Title"`, `w:styleId="Heading1"`, `w:styleId="Heading2"`, `w:styleId="Heading3"`, `<w:wordWrap w:val="0"/>`} {
				if !strings.Contains(styles, want) {
					t.Errorf("missing style %q", want)
				}
			}
			for _, absent := range []string{"Heading4", "Heading5", "Heading6", "noWrap", "微软雅黑", "Aptos", "EAF1FB", "155CCC", "164D9F", "DBE3ED"} {
				if strings.Contains(body+styles, absent) {
					t.Errorf("unwanted layout %q", absent)
				}
			}
			styleTree := documentDOCXTree(t, parts["word/styles.xml"])
			fonts := styleTree.find("rFonts")
			if len(fonts) == 0 || !regexp.MustCompile(`宋体|Songti|SimSun`).MatchString(fonts[0].attr("eastAsia")) {
				t.Error("missing formal Songti default font")
			}
			for _, color := range styleTree.find("color") {
				if color.attr("val") != "000000" {
					t.Errorf("non-black text style: %q", color.attr("val"))
				}
			}
			wantSizes := map[string]string{"Title": "48", "Heading1": "30", "Heading2": "28", "Heading3": "24"}
			for _, style := range styleTree.find("style") {
				if want, ok := wantSizes[style.attr("styleId")]; ok {
					sizes := style.find("sz")
					if len(sizes) != 1 || sizes[0].attr("val") != want {
						t.Errorf("wrong %s size; want %s half-points", style.attr("styleId"), want)
					}
					delete(wantSizes, style.attr("styleId"))
				}
			}
			if len(wantSizes) != 0 {
				t.Errorf("missing sized heading styles: %v", wantSizes)
			}
			for _, name := range []string{"word/document.xml", "word/styles.xml"} {
				for _, shading := range documentDOCXTree(t, parts[name]).find("shd") {
					fill := shading.attr("fill")
					if fill != "" && fill != "auto" && (len(fill) != 6 || fill[:2] != fill[2:4] || fill[:2] != fill[4:]) {
						t.Errorf("colored template shading in %s: %q", name, fill)
					}
				}
			}
		})
	}
}

func TestDocumentDOCXRelationshipsAndContentTypes(t *testing.T) {
	parts := documentDOCXParts(t, documentDOCXRender(t, documentDOCXFixture(i18n.En)))
	var types struct {
		XMLName   xml.Name `xml:"http://schemas.openxmlformats.org/package/2006/content-types Types"`
		Overrides []struct {
			PartName    string `xml:"PartName,attr"`
			ContentType string `xml:"ContentType,attr"`
		} `xml:"Override"`
	}
	// Default attributes are decoded separately so every advertised type is checked.
	var defaults struct {
		Items []struct {
			Extension   string `xml:"Extension,attr"`
			ContentType string `xml:"ContentType,attr"`
		} `xml:"Default"`
	}
	if err := xml.Unmarshal(parts["[Content_Types].xml"], &types); err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(parts["[Content_Types].xml"], &defaults); err != nil {
		t.Fatal(err)
	}
	if len(defaults.Items) != 2 || defaults.Items[0].Extension != "rels" || defaults.Items[0].ContentType != "application/vnd.openxmlformats-package.relationships+xml" || defaults.Items[1].Extension != "xml" || defaults.Items[1].ContentType != "application/xml" {
		t.Fatalf("invalid default content types: %+v", defaults)
	}
	wantTypes := map[string]string{
		"word/document.xml": "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml",
		"word/styles.xml":   "application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml",
		"word/settings.xml": "application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml",
		"word/header1.xml":  "application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml",
		"word/footer1.xml":  "application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml",
		"docProps/core.xml": "application/vnd.openxmlformats-package.core-properties+xml",
		"docProps/app.xml":  "application/vnd.openxmlformats-officedocument.extended-properties+xml",
	}
	for _, override := range types.Overrides {
		name := strings.TrimPrefix(override.PartName, "/")
		if _, exists := parts[name]; !exists || override.ContentType != wantTypes[name] {
			t.Errorf("invalid override: %+v", override)
		}
		delete(wantTypes, name)
	}
	if len(wantTypes) != 0 {
		t.Fatalf("missing overrides: %v", wantTypes)
	}
	for name, base := range map[string]string{"_rels/.rels": "", "word/_rels/document.xml.rels": "word"} {
		var relationships struct {
			XMLName xml.Name `xml:"http://schemas.openxmlformats.org/package/2006/relationships Relationships"`
			Items   []struct {
				ID         string `xml:"Id,attr"`
				Type       string `xml:"Type,attr"`
				Target     string `xml:"Target,attr"`
				TargetMode string `xml:"TargetMode,attr"`
			} `xml:"Relationship"`
		}
		if err := xml.Unmarshal(parts[name], &relationships); err != nil {
			t.Fatal(err)
		}
		ids := make(map[string]bool)
		wantCount := 3
		if name == "word/_rels/document.xml.rels" {
			wantCount = 4
		}
		if len(relationships.Items) != wantCount {
			t.Fatalf("wrong relationship count in %s: got %d, want %d", name, len(relationships.Items), wantCount)
		}
		wantDocumentTargets := map[string]string{"rIdStyles": "styles.xml", "rIdSettings": "settings.xml", "rIdHeader": "header1.xml", "rIdFooter": "footer1.xml"}
		for _, r := range relationships.Items {
			if ids[r.ID] || r.ID == "" || r.Type == "" {
				t.Errorf("invalid relationship ID/type: %+v", r)
			}
			ids[r.ID] = true
			if r.TargetMode != "" || strings.ContainsAny(r.Target, ":\\") || strings.HasPrefix(r.Target, "/") || strings.Contains(r.Target, "..") {
				t.Errorf("external/unsafe relationship: %+v", r)
			}
			if _, exists := parts[path.Join(base, r.Target)]; !exists {
				t.Errorf("missing relationship target: %+v", r)
			}
			if name == "_rels/.rels" && r.ID == "rIdDocument" && (r.Target != "word/document.xml" || r.Type != documentDOCXRelNS+"/officeDocument") {
				t.Error("invalid main document relationship")
			}
			if name != "_rels/.rels" {
				if r.Target != wantDocumentTargets[r.ID] || r.Type != documentDOCXRelNS+"/"+strings.TrimSuffix(strings.TrimSuffix(r.Target, "1.xml"), ".xml") {
					t.Errorf("wrong document relationship: %+v", r)
				}
				delete(wantDocumentTargets, r.ID)
			}
		}
		if name != "_rels/.rels" && len(wantDocumentTargets) != 0 {
			t.Errorf("missing document relationships: %v", wantDocumentTargets)
		}
	}
}

type documentDOCXTestField struct {
	instruction string
	anchors     int
	separated   bool
	simple      bool
}

func documentDOCXFields(t *testing.T, data []byte) []*documentDOCXTestField {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var fields, stack []*documentDOCXTestField
	inInstruction := false
	closeField := func(simple bool) {
		if len(stack) == 0 || stack[len(stack)-1].simple != simple || !stack[len(stack)-1].separated {
			t.Fatal("unbalanced Word field or missing cached-result separator")
		}
		fields = append(fields, stack[len(stack)-1])
		stack = stack[:len(stack)-1]
	}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch token := token.(type) {
		case xml.StartElement:
			if token.Name.Space != documentDOCXWordNS {
				continue
			}
			node := &documentDOCXNode{Attrs: token.Attr}
			switch token.Name.Local {
			case "altChunk", "object", "pict", "drawing":
				t.Fatalf("unsafe embedded feature: %s", token.Name.Local)
			case "fldSimple":
				stack = append(stack, &documentDOCXTestField{instruction: node.attr("instr"), separated: true, simple: true})
			case "fldChar":
				switch node.attr("fldCharType") {
				case "begin":
					stack = append(stack, &documentDOCXTestField{})
				case "separate":
					if len(stack) == 0 || stack[len(stack)-1].simple || stack[len(stack)-1].separated {
						t.Fatal("invalid Word field separator")
					}
					stack[len(stack)-1].separated = true
				case "end":
					closeField(false)
				default:
					t.Fatalf("unknown Word field marker: %q", node.attr("fldCharType"))
				}
			case "instrText":
				if len(stack) == 0 || stack[len(stack)-1].separated {
					t.Fatal("instruction outside a field's instruction region")
				}
				inInstruction = true
			case "hyperlink":
				if len(stack) == 0 || !stack[len(stack)-1].separated {
					t.Fatal("TOC link outside a cached field result")
				}
				stack[len(stack)-1].anchors++
			}
		case xml.EndElement:
			if token.Name.Space == documentDOCXWordNS {
				if token.Name.Local == "instrText" {
					inInstruction = false
				}
				if token.Name.Local == "fldSimple" {
					closeField(true)
				}
			}
		case xml.CharData:
			if inInstruction {
				stack[len(stack)-1].instruction += string(token)
			}
		}
	}
	if len(stack) != 0 {
		t.Fatal("unterminated Word field")
	}
	return fields
}

func TestDocumentDOCXInternalBookmarksAndSafety(t *testing.T) {
	view := documentDOCXFixture(i18n.Zh)
	view.Name += ` </w:t><w:altChunk r:id="evil"/>`
	view.Entries[1].ID = `bad" <id> & /`
	view.Entries[4].ID = view.Entries[1].ID // Names remain unique even with duplicate input IDs.
	parts := documentDOCXParts(t, documentDOCXRender(t, view))
	decoder := xml.NewDecoder(bytes.NewReader(parts["word/document.xml"]))
	bookmarks, ends := make(map[string]string), make(map[string]bool)
	var anchors []string
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Space != documentDOCXWordNS {
			t.Fatalf("non-Word element: %+v", start.Name)
		}
		attrs := make(map[string]string)
		for _, attr := range start.Attr {
			if attr.Name.Space == documentDOCXWordNS {
				attrs[attr.Name.Local] = attr.Value
			}
			if attr.Name.Space == documentDOCXRelNS && start.Name.Local != "footerReference" && start.Name.Local != "headerReference" {
				t.Errorf("unexpected relationship reference: %+v", start)
			}
		}
		switch start.Name.Local {
		case "bookmarkStart":
			if _, duplicate := bookmarks[attrs["name"]]; duplicate || attrs["name"] == "" {
				t.Fatalf("duplicate/empty bookmark: %+v", start)
			}
			bookmarks[attrs["name"]] = attrs["id"]
		case "bookmarkEnd":
			if ends[attrs["id"]] {
				t.Fatalf("duplicate bookmark end: %+v", start)
			}
			ends[attrs["id"]] = true
		case "hyperlink":
			anchors = append(anchors, attrs["anchor"])
		case "altChunk", "object", "pict", "drawing":
			t.Fatalf("unsafe/unexpected document feature: %+v", start.Name)
		}
	}
	if len(bookmarks) != len(view.Entries)+6 || len(anchors) != len(bookmarks) || len(ends) != len(bookmarks) {
		t.Fatalf("bookmark/TOC mismatch: %v, %v, %v", bookmarks, anchors, ends)
	}
	seenIDs, seenAnchors := make(map[string]bool), make(map[string]bool)
	for name, id := range bookmarks {
		if !regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,39}$`).MatchString(name) || seenIDs[id] {
			t.Errorf("unsafe bookmark name or duplicate ID: %q, %q", name, id)
		}
		seenIDs[id] = true
	}
	for _, anchor := range anchors {
		id, exists := bookmarks[anchor]
		if !exists || !ends[id] || seenAnchors[anchor] {
			t.Errorf("unresolved or duplicate TOC bookmark %s", anchor)
		}
		seenAnchors[anchor] = true
	}
	if !strings.Contains(strings.Join(documentDOCXParagraphs(t, parts["word/document.xml"]), "\n"), view.Name) {
		t.Fatal("markup-like user text was not retained as text")
	}
	tocCount, pageCount := 0, 0
	for name, body := range parts {
		for _, absent := range []string{"macroEnabled", "vbaProject", "TargetMode=", "aFChunk", "<!DOCTYPE", "<!ENTITY"} {
			if strings.Contains(string(body), absent) || strings.Contains(name, absent) {
				t.Errorf("unsafe package feature %q in %s", absent, name)
			}
		}
		if !strings.HasPrefix(name, "word/") || strings.Contains(name, "/_rels/") {
			continue
		}
		for _, field := range documentDOCXFields(t, body) {
			instruction := strings.TrimSpace(field.instruction)
			tokens := strings.Fields(instruction)
			if len(tokens) == 0 {
				t.Fatal("empty Word field instruction")
			}
			switch tokens[0] {
			case "TOC":
				tocCount++
				if name != "word/document.xml" || field.anchors != len(bookmarks) {
					t.Errorf("TOC lacks cached internal links: %s, %+v", name, field)
				}
				flags := make(map[string]bool)
				for i := 1; i < len(tokens); i++ {
					flag := tokens[i]
					if flags[flag] {
						t.Fatalf("duplicate TOC switch: %q", instruction)
					}
					flags[flag] = true
					switch flag {
					case `\o`:
						i++
						if i == len(tokens) || tokens[i] != `"1-3"` {
							t.Fatalf("unsafe TOC heading range: %q", instruction)
						}
					case `\h`, `\z`, `\u`:
					default:
						t.Fatalf("unsafe TOC switch: %q", instruction)
					}
				}
				if !flags[`\o`] || !flags[`\h`] {
					t.Errorf("TOC lacks heading range/hyperlinks: %q", instruction)
				}
			case "PAGEREF":
				if name != "word/document.xml" || len(tokens) < 2 || len(tokens) > 3 || len(tokens) == 3 && tokens[2] != `\h` {
					t.Fatalf("unsafe page reference: %q", instruction)
				}
				if _, exists := bookmarks[tokens[1]]; !exists {
					t.Errorf("page reference to unknown bookmark: %q", instruction)
				}
			case "PAGE":
				pageCount++
				if name != "word/footer1.xml" || len(tokens) != 1 {
					t.Errorf("unsafe/misplaced page field: %s, %q", name, instruction)
				}
			default:
				t.Fatalf("unsafe Word field in %s: %q", name, instruction)
			}
		}
	}
	if tocCount != 1 || pageCount != 1 {
		t.Errorf("expected one TOC and one footer PAGE field; got %d, %d", tocCount, pageCount)
	}
}

func TestDocumentDOCXEscapingControlsAndLongTokens(t *testing.T) {
	view := documentDOCXFixture(i18n.Zh)
	invalid := "中文 & <标签> \"引号\" '单引号'\x00\x01\x0b\x0c\x1f\ufffe\uffff\xff🙂"
	view.Name = invalid
	view.Entries[1].Body = "  leading  \r\n\t中文\rnext\ntrailing  "
	long := strings.Repeat("x", 20<<10)
	view.Entries[1].URL = "https://example.invalid/" + long
	view.Entries[1].Query[0].Value = long
	parts := documentDOCXParts(t, documentDOCXRender(t, view))
	paragraphs := documentDOCXParagraphs(t, parts["word/document.xml"])
	text := strings.Join(paragraphs, "\n")
	wantName := "中文 & <标签> \"引号\" '单引号'" + strings.Repeat("\ufffd", 8) + "🙂"
	if !strings.Contains(text, wantName) {
		t.Errorf("unsafe characters not sanitized: %q", text[:min(len(text), 200)])
	}
	if !strings.Contains(text, long) || strings.ContainsRune(text, '\u200b') || strings.ContainsRune(text, '\u00ad') {
		t.Error("long tokens modified with hidden wrapping characters")
	}
	found := false
	for _, paragraph := range paragraphs {
		found = found || paragraph == "  leading  \n\t中文\nnext\ntrailing  "
	}
	if !found {
		t.Fatal("CRLF/CR, tabs or whitespace not preserved")
	}
	var core struct {
		Title string `xml:"http://purl.org/dc/elements/1.1/ title"`
	}
	if err := xml.Unmarshal(parts["docProps/core.xml"], &core); err != nil || core.Title != wantName {
		t.Fatalf("core title escaping: %q, %v", core.Title, err)
	}
}

func TestDocumentDOCXNoRedundantBodyAndEmptyExample(t *testing.T) {
	view := documentView{L: i18n.DocumentExportFor(i18n.En), Name: "No body", Entries: []documentEntry{{Name: "GET request", Method: "GET", URL: "{{host}}", Authentication: "No authentication", BodyMode: "none", Example: true, Status: 204}}}
	parts := documentDOCXParts(t, documentDOCXRender(t, view))
	paragraphs := documentDOCXParagraphs(t, parts["word/document.xml"])
	text := strings.Join(paragraphs, "\n")
	for _, paragraph := range paragraphs {
		if paragraph == view.L.Body || paragraph == view.L.BodyMode || strings.HasPrefix(paragraph, view.L.Body+":") || strings.HasPrefix(paragraph, view.L.BodyMode+":") {
			t.Fatal("GET request has an empty request-body label")
		}
	}
	if strings.Contains(text, view.L.NoExample) {
		t.Fatal("present empty saved response was reported as missing")
	}
	if !strings.Contains(text, view.L.ResponseExample) || !strings.Contains(text, "204") {
		t.Fatal("empty saved response lost status/section")
	}
}

func TestDocumentDOCXFormalTemplateSectionsAndRevisions(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			view := documentDOCXFixture(lang)
			parts := documentDOCXParts(t, documentDOCXRender(t, view))
			root := documentDOCXTree(t, parts["word/document.xml"])
			bodies := root.find("body")
			if len(bodies) != 1 {
				t.Fatalf("expected one document body, got %d", len(bodies))
			}
			body := bodies[0]
			sections := body.find("sectPr")
			if len(sections) != 3 {
				t.Fatalf("expected cover/revisions, contents and body sections, got %d", len(sections))
			}
			for i, section := range sections {
				sizes, margins := section.children("pgSz"), section.children("pgMar")
				if len(sizes) != 1 || sizes[0].attr("w") != "11906" || sizes[0].attr("h") != "16838" {
					t.Errorf("section %d is not A4", i)
				}
				if len(margins) != 1 {
					t.Fatalf("section %d lacks margins", i)
				}
				for key, want := range map[string]string{"top": "1440", "bottom": "1440", "left": "1080", "right": "1080", "header": "850", "footer": "992"} {
					if got := margins[0].attr(key); got != want {
						t.Errorf("section %d %s margin: got %q, want %s", i, key, got, want)
					}
				}
			}
			var groups []string
			var group strings.Builder
			for _, block := range body.Children {
				group.WriteString(block.text())
				group.WriteByte('\n')
				if len(block.find("sectPr")) > 0 {
					groups = append(groups, group.String())
					group.Reset()
				}
			}
			if len(groups) != 3 || strings.TrimSpace(group.String()) != "" {
				t.Fatal("section boundaries do not delimit the entire document")
			}
			title := fmt.Sprintf(view.L.WordTitle, view.Name)
			wantTitle := view.Name + "接口说明书"
			if lang == i18n.En {
				wantTitle = view.Name + " API Specification"
			}
			if title != wantTitle {
				t.Errorf("formal localized cover title: got %q, want %q", title, wantTitle)
			}
			wantDate := "二〇三一年四月"
			if lang == i18n.En {
				wantDate = view.Date
			}
			for _, want := range []string{title, wantDate, view.L.Revisions} {
				if !strings.Contains(groups[0], want) {
					t.Errorf("cover/revision section missing %q", want)
				}
			}
			if strings.Index(groups[0], title) > strings.Index(groups[0], view.L.Revisions) || strings.Contains(groups[0], view.L.Contents) || !strings.Contains(groups[1], view.L.Contents) {
				t.Error("cover, revision records and contents are out of order")
			}
			headings := documentDOCXBookmarkedHeadings(t, root)
			n := len(view.Entries)
			wantHeadings := []struct {
				id    int
				num   string
				label string
			}{{0, "1", view.L.Introduction}, {n + 1, "1.1", view.L.Purpose}, {n + 2, "1.2", view.L.Scope}, {n + 3, "2", view.L.Interfaces}, {n + 4, "3", view.L.StatusCodes}, {n + 5, "4", view.L.Safety}}
			previous := -1
			for _, want := range wantHeadings {
				text := headings[want.id]
				if !regexp.MustCompile(`^`+regexp.QuoteMeta(want.num)+`[ \t]+`).MatchString(text) || !strings.Contains(text, want.label) {
					t.Errorf("wrong numbered heading %d: %q", want.id, text)
				}
				index := strings.Index(groups[2], text)
				if text == "" || index <= previous || !strings.Contains(groups[1], text) {
					t.Errorf("body/TOC ordering mismatch for heading %d: %q", want.id, text)
				}
				previous = index
			}
			if !strings.Contains(groups[2], view.L.Privacy) || !strings.Contains(groups[2], view.Entries[1].URL) {
				t.Error("request details or sharing review are outside the body section")
			}
			tables := body.find("tbl")
			if len(tables) == 0 {
				t.Fatal("missing editable revision table")
			}
			revisions := tables[0].rows()
			if len(revisions) != 30 || len(tables[0].find("gridCol")) != 6 {
				t.Fatalf("revision table needs six columns and 29 blank rows: %d rows", len(revisions))
			}
			seen := make(map[string]bool)
			for i, row := range revisions {
				if len(row) != 6 {
					t.Fatalf("revision row %d has %d columns", i, len(row))
				}
				for _, cell := range row {
					if i == 0 {
						if strings.TrimSpace(cell) == "" || seen[cell] {
							t.Errorf("empty/duplicate revision column name: %q", cell)
						}
						seen[cell] = true
					} else if strings.TrimSpace(cell) != "" {
						t.Errorf("revision row %d contains a fabricated person, date or example: %q", i, cell)
					}
				}
			}
			for _, date := range regexp.MustCompile(`\b\d{4}[-/]\d{2}[-/]\d{2}\b`).FindAllString(strings.Join(documentDOCXParagraphs(t, parts["word/document.xml"]), "\n"), -1) {
				if date != view.Date {
					t.Errorf("unexpected template date: %q", date)
				}
			}
			header := documentDOCXTree(t, parts["word/header1.xml"])
			rightTitle := false
			for _, style := range documentDOCXTree(t, parts["word/styles.xml"]).find("style") {
				if style.attr("styleId") == "Header" {
					for _, alignment := range style.find("jc") {
						rightTitle = rightTitle || alignment.attr("val") == "right"
					}
				}
			}
			if !rightTitle || !strings.Contains(header.text(), title) {
				t.Error("missing right-aligned title header")
			}
		})
	}
}

func TestDocumentDOCXHierarchicalNumbering(t *testing.T) {
	view := documentDOCXFixture(i18n.En)
	view.Entries = []documentEntry{
		{Name: "Accounts", Folder: true},
		{Name: "Create account", Depth: 1, Method: "POST", URL: "{{host}}/accounts"},
		{Name: "Nested folder", Depth: 1, Folder: true},
		{Name: "Nested request", Depth: 2, Method: "GET", URL: "{{host}}/nested"},
		{Name: "Root request", Method: "GET", URL: "{{host}}/root"},
	}
	parts := documentDOCXParts(t, documentDOCXRender(t, view))
	root := documentDOCXTree(t, parts["word/document.xml"])
	headings := documentDOCXBookmarkedHeadings(t, root)
	for i, number := range []string{"2.1", "2.1.1", "2.1.2", "2.1.2.1", "2.2"} {
		text := headings[i+1]
		if !regexp.MustCompile(`^`+regexp.QuoteMeta(number)+`[ \t]+`).MatchString(text) || !strings.Contains(text, view.Entries[i].Name) {
			t.Errorf("entry %d lost hierarchical numbering: %q", i, text)
		}
	}
	for _, p := range root.find("p") {
		if len(p.find("bookmarkStart")) == 0 {
			continue
		}
		styles := p.find("pStyle")
		if len(styles) != 1 || !regexp.MustCompile(`^Heading[123]$`).MatchString(styles[0].attr("val")) {
			t.Errorf("numbered entry lacks an outline heading: %q", p.text())
		}
	}
}

func TestDocumentDOCXParameterColumnsAndInferredTypes(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			view := documentDOCXFixture(lang)
			view.Entries[1].Body = `{"zText":"hello","bNumber":12.5,"aArray":[{"nested":"hidden"}],"cBool":false,"dNull":null,"eObject":{"secretNested":true}}`
			view.Entries[1].ExampleBody = strings.Replace(view.Entries[1].Body, "hello", "saved hello", 1)
			view.Entries[1].Query[0].Value = "123"
			view.Entries[1].Query[1].Value = "true"
			parts := documentDOCXParts(t, documentDOCXRender(t, view))
			root := documentDOCXTree(t, parts["word/document.xml"])
			requestColumns := []string{view.L.Name, view.L.FieldExample, view.L.FieldType, view.L.Required, view.L.FieldDescription}
			responseColumns := []string{view.L.Name, view.L.FieldExample, view.L.FieldType, view.L.FieldDescription}
			requestTables := documentDOCXTables(root, requestColumns)
			if len(requestTables) < 3 {
				t.Fatalf("missing five-column request headers/parameter tables: %d", len(requestTables))
			}
			wantTypes := map[string]string{"aArray": "Array", "bNumber": "Number", "cBool": "Boolean", "dNull": "Null", "eObject": "Object", "zText": "String"}
			requestRows := make(map[string][]string)
			var jsonOrder []string
			for _, table := range requestTables {
				if len(table.find("gridCol")) != 5 || len(table.find("tblHeader")) != 1 {
					t.Error("request table lacks five grid columns or repeating header")
				}
				for _, row := range table.rows()[1:] {
					if len(row) != 5 {
						t.Fatalf("request row is not five columns: %v", row)
					}
					if row[3] != view.L.NotSpecified {
						t.Errorf("fabricated required flag for %s: %q", row[0], row[3])
					}
					requestRows[row[0]] = row
					if _, jsonField := wantTypes[row[0]]; jsonField {
						jsonOrder = append(jsonOrder, row[0])
					}
				}
			}
			wantOrder := []string{"aArray", "bNumber", "cBool", "dNull", "eObject", "zText"}
			if !reflect.DeepEqual(jsonOrder, wantOrder) {
				t.Errorf("JSON request fields are not top-level and sorted: %v", jsonOrder)
			}
			for key, want := range wantTypes {
				row := requestRows[key]
				if len(row) != 5 || row[2] != want || (want == "Array" || want == "Object") != (row[1] == "") {
					t.Errorf("request field %s needs example and type %s: %v", key, want, row)
				}
			}
			for _, key := range []string{"name", "unused", "X-Ticket", "file", "notes"} {
				row := requestRows[key]
				if len(row) != 5 || row[2] != "String" {
					t.Errorf("query/header/form field %s must remain string: %v", key, row)
				}
			}
			for _, key := range []string{"unused", "notes"} {
				row := requestRows[key]
				if len(row) != 5 || !strings.Contains(row[4], view.L.Disabled) {
					t.Errorf("disabled state is not in the description of %s: %v", key, row)
				}
			}
			for _, key := range []string{"nested", "secretNested"} {
				if _, fabricated := requestRows[key]; fabricated {
					t.Errorf("nested JSON key was flattened into a field: %s", key)
				}
			}
			responseTables := documentDOCXTables(root, responseColumns)
			if len(responseTables) != 3 {
				t.Fatalf("expected a four-column response parameter table per request, got %d", len(responseTables))
			}
			for _, table := range responseTables[1:] {
				if len(table.rows()) != 1 {
					t.Error("request without a JSON response example fabricated parameter rows")
				}
			}
			responseRows := responseTables[0].rows()[1:]
			if len(responseRows) != len(wantOrder) || len(responseTables[0].find("gridCol")) != 4 {
				t.Fatalf("wrong response table dimensions: %v", responseRows)
			}
			for i, row := range responseRows {
				if len(row) != 4 || row[0] != wantOrder[i] || row[2] != wantTypes[row[0]] || (row[2] == "Array" || row[2] == "Object") != (row[1] == "") {
					t.Errorf("wrong response field/example/type: %v", row)
				}
			}
			styleTree := documentDOCXTree(t, parts["word/styles.xml"])
			styleByID := make(map[string]*documentDOCXNode)
			for _, style := range styleTree.find("style") {
				styleByID[style.attr("styleId")] = style
			}
			for _, table := range root.find("tbl") {
				wantWidth := "9746"
				if len(table.find("gridCol")) == 6 {
					wantWidth = "8585"
				}
				widths, layouts := table.find("tblW"), table.find("tblLayout")
				if len(widths) != 1 || widths[0].attr("w") != wantWidth || widths[0].attr("type") != "dxa" || len(layouts) != 1 || layouts[0].attr("type") != "fixed" {
					t.Error("template table has an incorrect fixed width")
				}
				total := 0
				for _, col := range table.find("gridCol") {
					width, err := strconv.Atoi(col.attr("w"))
					if err != nil || width <= 0 {
						t.Fatalf("invalid table grid width: %q", col.attr("w"))
					}
					total += width
				}
				if strconv.Itoa(total) != wantWidth {
					t.Errorf("table grid does not match the fixed table width: %d", total)
				}
			}
			for _, code := range []string{view.Entries[1].Body, view.Entries[1].Curl, view.Entries[1].ExampleBody} {
				found := false
				for _, table := range root.find("tbl") {
					rows := table.rows()
					if len(rows) != 1 || len(rows[0]) != 1 || rows[0][0] != code {
						continue
					}
					found = true
					borders := table.find("tblBorders")
					if len(borders) == 0 {
						for _, ref := range table.find("tblStyle") {
							if style := styleByID[ref.attr("val")]; style != nil {
								borders = append(borders, style.find("tblBorders")...)
							}
						}
					}
					if len(borders) == 0 {
						t.Error("code table has no editable cell border")
					}
					for _, edge := range []string{"top", "bottom", "left", "right"} {
						present := false
						for _, border := range borders {
							for _, side := range border.children(edge) {
								present = present || side.attr("val") == "single" && side.attr("color") == "000000"
							}
						}
						if !present {
							t.Errorf("code table lacks formal %s border", edge)
						}
					}
				}
				if !found {
					t.Errorf("code example is not in a single-cell editable table: %q", code)
				}
			}
		})
	}
}

func TestDocumentDOCXJSONRootsAndInvalidData(t *testing.T) {
	for _, test := range []struct {
		name, body, wantType string
	}{
		{"string", `"root text"`, "String"},
		{"number", `42.5`, "Number"},
		{"boolean", `true`, "Boolean"},
		{"null", `null`, "Null"},
		{"array", `[{"child":1},"two",false]`, "Array"},
		{"empty array", `[]`, "Array"},
		{"empty object", `{}`, ""},
		{"malformed JSON", `{"unfinished":`, ""},
		{"trailing JSON", `{"a":1} {"b":2}`, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			view := documentDOCXFixture(i18n.En)
			view.Entries = []documentEntry{{Name: "JSON root", Method: "POST", URL: "{{host}}/root", BodyMode: "json", ContentType: "application/json", Body: test.body, Example: true, Status: 200, ExampleType: "application/json", ExampleBody: test.body}}
			parts := documentDOCXParts(t, documentDOCXRender(t, view))
			root := documentDOCXTree(t, parts["word/document.xml"])
			for _, header := range [][]string{{view.L.Name, view.L.FieldExample, view.L.FieldType, view.L.Required, view.L.FieldDescription}, {view.L.Name, view.L.FieldExample, view.L.FieldType, view.L.FieldDescription}} {
				tables := documentDOCXTables(root, header)
				wantTables := 1
				if len(header) == 5 {
					wantTables = 2
				}
				if len(tables) != wantTables {
					t.Fatalf("incorrect number of template parameter tables: %d", len(tables))
				}
				rows := tables[len(tables)-1].rows()
				if test.wantType == "" {
					if len(rows) != 1 {
						t.Errorf("empty/invalid JSON fabricated parameter rows: %v", rows)
					}
					continue
				}
				if len(rows) != 2 || len(rows[1]) != len(header) || rows[1][0] != "$" || rows[1][2] != test.wantType || (test.wantType == "Array") != (rows[1][1] == "") {
					t.Fatalf("incorrect scalar/array root inference: %v", rows)
				}
				if len(header) == 5 && rows[1][3] != view.L.NotSpecified {
					t.Errorf("root field has a fabricated required flag: %v", rows[1])
				}
			}
			paragraphs := documentDOCXParagraphs(t, parts["word/document.xml"])
			found := false
			for _, paragraph := range paragraphs {
				found = found || paragraph == test.body
			}
			if !found {
				t.Error("type inference modified or discarded the original code example")
			}
			if test.wantType == "" && !strings.Contains(strings.Join(paragraphs, "\n"), view.L.NoParameters) {
				t.Error("missing explanation when no parameters can be inferred")
			}
		})
	}
}

func TestDocumentDOCXSavedHTTPStatusConventions(t *testing.T) {
	view := documentDOCXFixture(i18n.En)
	view.Entries = []documentEntry{
		{Name: "Created", Method: "POST", URL: "{{host}}/created", Example: true, Status: 201},
		{Name: "No content", Method: "DELETE", URL: "{{host}}/deleted", Example: true, Status: 204},
		{Name: "Not found", Method: "GET", URL: "{{host}}/missing", Example: true, Status: 404},
		{Name: "Created again", Method: "POST", URL: "{{host}}/again", Example: true, Status: 201},
		{Name: "No saved example", Method: "GET", URL: "{{host}}/unsaved", Status: 500},
	}
	parts := documentDOCXParts(t, documentDOCXRender(t, view))
	root := documentDOCXTree(t, parts["word/document.xml"])
	tables := documentDOCXTables(root, []string{view.L.Status, view.L.StatusMeaning})
	if len(tables) != 1 {
		t.Fatalf("expected one HTTP status-conventions table, got %d", len(tables))
	}
	want := map[string]bool{"201": true, "204": true, "404": true}
	for _, row := range tables[0].rows()[1:] {
		if len(row) != 2 || !want[row[0]] || strings.TrimSpace(row[1]) == "" {
			t.Errorf("invented, duplicate or unexplained HTTP status: %v", row)
			continue
		}
		delete(want, row[0])
	}
	if len(want) != 0 {
		t.Errorf("missing saved HTTP statuses: %v", want)
	}
	text := strings.Join(documentDOCXParagraphs(t, parts["word/document.xml"]), "\n")
	if strings.Contains(text, "555") || !strings.Contains(text, view.L.StatusCodesHelp) {
		t.Error("status conventions contain template business codes or lack saved-example guidance")
	}
	view.Entries = view.Entries[len(view.Entries)-1:]
	parts = documentDOCXParts(t, documentDOCXRender(t, view))
	tables = documentDOCXTables(documentDOCXTree(t, parts["word/document.xml"]), []string{view.L.Status, view.L.StatusMeaning})
	if len(tables) != 1 || len(tables[0].rows()) != 1 {
		t.Error("a collection without saved responses fabricated status conventions")
	}
}

func TestDocumentDOCXPreviewMirrorsEditableContent(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.Zh, i18n.En} {
		t.Run(string(lang), func(t *testing.T) {
			view := documentDOCXFixture(lang)
			withoutPreview := documentDOCXRender(t, view)
			out, preview := &documentWriter{}, &documentWriter{}
			if err := documentWriteDOCX(out, preview, view); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out.Bytes(), withoutPreview) {
				t.Error("optional textual preview changed the DOCX package")
			}
			if !utf8.Valid(preview.Bytes()) || bytes.IndexByte(preview.Bytes(), 0) >= 0 || bytes.Contains(preview.Bytes(), []byte("PK\x03\x04")) || strings.Contains(preview.String(), "<w:") || preview.Len() > maxOutput {
				t.Fatal("preview contains ZIP/XML/binary data or exceeds its limit")
			}
			wantDate := "二〇三一年四月"
			if lang == i18n.En {
				wantDate = view.Date
			}
			for _, want := range []string{fmt.Sprintf(view.L.WordTitle, view.Name), wantDate, view.L.Revisions, view.L.Contents, view.L.Introduction, view.L.Purpose, view.L.Scope, view.L.Interfaces, view.L.RequestHeaders, view.L.RequestParameters, view.L.ResponseParameters, view.L.StatusCodes, view.L.Safety, view.L.Privacy, view.L.Required, view.L.NotSpecified, view.L.Disabled, "X-Ticket", "201", view.Entries[1].URL, view.Entries[1].Body, view.Entries[1].Curl, view.Entries[1].ExampleBody} {
				if !strings.Contains(preview.String(), want) {
					t.Errorf("textual preview omits %q", want)
				}
			}
			secondOut, secondPreview := &documentWriter{}, &documentWriter{}
			if err := documentWriteDOCX(secondOut, secondPreview, view); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out.Bytes(), secondOut.Bytes()) || !bytes.Equal(preview.Bytes(), secondPreview.Bytes()) {
				t.Error("fixed ISO date did not produce deterministic DOCX and preview")
			}
			view.Date = "2031-05-24"
			changedOut, changedPreview := &documentWriter{}, &documentWriter{}
			if err := documentWriteDOCX(changedOut, changedPreview, view); err != nil {
				t.Fatal(err)
			}
			changedDate := "二〇三一年五月"
			if lang == i18n.En {
				changedDate = view.Date
			}
			if bytes.Equal(out.Bytes(), changedOut.Bytes()) || !strings.Contains(changedPreview.String(), changedDate) || strings.Contains(changedPreview.String(), wantDate) {
				t.Error("cover date is ignored or taken from the wall clock instead of documentView.Date")
			}
		})
	}
}

func TestDocumentDOCXLimits(t *testing.T) {
	t.Run("aggregate XML despite compressible content", func(t *testing.T) {
		view := documentDOCXFixture(i18n.En)
		view.Entries[1].Body = strings.Repeat("a", maxOutput/3)
		view.Entries[1].Curl = strings.Repeat("b", maxOutput/3)
		view.Entries[1].ExampleBody = strings.Repeat("c", maxOutput/3)
		out := &documentWriter{}
		if err := documentWriteDOCX(out, nil, view); !errors.Is(err, ErrLimit) {
			t.Fatalf("expected aggregate XML ErrLimit, got %v", err)
		}
		if out.Len() != 0 {
			t.Error("XML failure produced a partial ZIP")
		}
	})
	t.Run("escaped expansion", func(t *testing.T) {
		view := documentDOCXFixture(i18n.En)
		view.Entries[1].Body = strings.Repeat("<", maxOutput/4)
		if err := documentWriteDOCX(&documentWriter{}, nil, view); !errors.Is(err, ErrLimit) {
			t.Fatalf("expected escaped XML ErrLimit, got %v", err)
		}
	})
	t.Run("textual preview", func(t *testing.T) {
		preview := &documentWriter{}
		if _, err := preview.WriteString(strings.Repeat("p", maxOutput-64)); err != nil {
			t.Fatal(err)
		}
		if err := documentWriteDOCX(&documentWriter{}, preview, documentDOCXFixture(i18n.En)); !errors.Is(err, ErrLimit) {
			t.Fatalf("expected preview ErrLimit, got %v", err)
		}
		if preview.Len() > maxOutput {
			t.Fatalf("preview exceeded bound: %d", preview.Len())
		}
	})
	t.Run("compressed output", func(t *testing.T) {
		out := &documentWriter{}
		if _, err := out.WriteString(strings.Repeat("p", maxOutput-64)); err != nil {
			t.Fatal(err)
		}
		if err := documentWriteDOCX(out, nil, documentDOCXFixture(i18n.En)); !errors.Is(err, ErrLimit) {
			t.Fatalf("expected output ErrLimit, got %v", err)
		}
		if out.Len() > maxOutput {
			t.Fatalf("output exceeded bound: %d", out.Len())
		}
	})
}
