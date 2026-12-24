package shareexport

import (
	"archive/zip"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	documentDOCXWordNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	documentDOCXRelNS  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	documentDOCXWidth  = 9746
)

func documentWriteDOCX(out, preview *documentWriter, view documentView) error {
	x := documentDOCXXML{out: &documentWriter{}}
	type part struct {
		name       string
		start, end int
	}
	var parts []part
	add := func(name string, build func()) {
		if x.err != nil {
			return
		}
		start := x.out.Len()
		x.raw(xml.Header)
		build()
		parts = append(parts, part{name, start, x.out.Len()})
	}
	add("[Content_Types].xml", func() { x.raw(documentDOCXContentTypes) })
	add("_rels/.rels", func() { x.raw(documentDOCXPackageRels) })
	add("docProps/core.xml", func() {
		x.raw(`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>`)
		x.escaped(view.Name)
		x.raw(`</dc:title><dc:creator>Apix</dc:creator><cp:lastModifiedBy>Apix</cp:lastModifiedBy></cp:coreProperties>`)
	})
	add("docProps/app.xml", func() {
		x.raw(`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"><Application>Apix</Application></Properties>`)
	})
	add("word/styles.xml", func() { x.styles(view.L.Language) })
	add("word/settings.xml", func() {
		x.raw(`<w:settings xmlns:w="` + documentDOCXWordNS + `"><w:defaultTabStop w:val="420"/><w:updateFields w:val="true"/></w:settings>`)
	})
	add("word/_rels/document.xml.rels", func() { x.raw(documentDOCXDocumentRels) })
	add("word/header1.xml", func() {
		x.raw(`<w:hdr xmlns:w="` + documentDOCXWordNS + `"><w:p><w:pPr><w:pStyle w:val="Header"/><w:pBdr><w:bottom w:val="single" w:sz="4" w:space="1" w:color="000000"/></w:pBdr></w:pPr>`)
		x.run(fmt.Sprintf(view.L.WordTitle, view.Name), "")
		x.raw(`</w:p></w:hdr>`)
	})
	add("word/footer1.xml", func() {
		x.raw(`<w:ftr xmlns:w="` + documentDOCXWordNS + `"><w:p><w:pPr><w:pStyle w:val="Footer"/></w:pPr>`)
		x.run("- ", "")
		x.raw(`<w:fldSimple w:instr=" PAGE "><w:r><w:t>1</w:t></w:r></w:fldSimple>`)
		x.run(" -", "")
		x.raw(`</w:p></w:ftr>`)
	})
	x.preview = preview
	add("word/document.xml", func() { x.document(view) })
	if x.err != nil {
		return x.err
	}

	archive := zip.NewWriter(out)
	for _, p := range parts {
		// Fixed DOS fields keep ZIP metadata independent of the export date.
		w, err := archive.CreateHeader(&zip.FileHeader{Name: p.name, Method: zip.Deflate, ModifiedDate: 33})
		if err != nil {
			_ = archive.Close()
			return err
		}
		if _, err = w.Write(x.out.Bytes()[p.start:p.end]); err != nil {
			_ = archive.Close()
			return err
		}
	}
	return archive.Close()
}

// The shared XML buffer bounds the aggregate uncompressed package size.
type documentDOCXXML struct {
	out, preview *documentWriter
	err          error
}

func (x *documentDOCXXML) raw(s string) {
	if x.err == nil {
		_, x.err = x.out.WriteString(s)
	}
}

func documentDOCXRune(r rune) rune {
	if !(r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r <= 0xd7ff || r >= 0xe000 && r <= 0xfffd || r >= 0x10000 && r <= 0x10ffff) {
		return utf8.RuneError
	}
	return r
}

func (x *documentDOCXXML) text(s string) {
	if x.err == nil && x.preview != nil {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
		_, x.err = x.preview.WriteString(strings.Map(documentDOCXRune, s))
	}
}

func (x *documentDOCXXML) escaped(s string) {
	if x.err != nil {
		return
	}
	var scratch [512]byte
	buf := scratch[:0]
	flush := func() {
		if x.err == nil {
			x.err = xml.EscapeText(x.out, buf)
		}
		buf = scratch[:0]
	}
	for _, r := range s {
		if x.err != nil {
			return
		}
		r = documentDOCXRune(r)
		if len(buf)+utf8.RuneLen(r) > cap(buf) {
			flush()
		}
		buf = utf8.AppendRune(buf, r)
	}
	flush()
}

func (x *documentDOCXXML) run(s, style string) {
	if x.err != nil {
		return
	}
	x.text(s)
	x.raw(`<w:r>`)
	if style != "" {
		x.raw(`<w:rPr><w:rStyle w:val="` + style + `"/></w:rPr>`)
	}
	for x.err == nil {
		i := strings.IndexAny(s, "\r\n\t")
		text := s
		if i >= 0 {
			text = s[:i]
		}
		x.raw(`<w:t xml:space="preserve">`)
		x.escaped(text)
		x.raw(`</w:t>`)
		if i < 0 {
			break
		}
		if s[i] == '\t' {
			x.raw(`<w:tab/>`)
		} else {
			x.raw(`<w:br/>`)
		}
		next := i + 1
		if s[i] == '\r' && next < len(s) && s[next] == '\n' {
			next++
		}
		s = s[next:]
	}
	x.raw(`</w:r>`)
}

func (x *documentDOCXXML) paragraphStart(style string, indent int, pageBreak bool) {
	x.raw(`<w:p><w:pPr><w:pStyle w:val="` + style + `"/>`)
	if pageBreak {
		x.raw(`<w:pageBreakBefore/>`)
	}
	if indent > 0 {
		x.raw(`<w:ind w:left="` + strconv.Itoa(indent) + `"/>`)
	}
	x.raw(`</w:pPr>`)
}

func (x *documentDOCXXML) paragraph(style, text string) {
	x.paragraphStart(style, 0, false)
	x.run(text, "")
	x.raw(`</w:p>`)
	if text != "" {
		x.text("\n\n")
	}
}

func (x *documentDOCXXML) heading(level int, title string, bookmark int, pageBreak bool) {
	x.paragraphStart("Heading"+strconv.Itoa(level), 0, pageBreak)
	if bookmark >= 0 {
		x.raw(`<w:bookmarkStart w:id="` + strconv.Itoa(bookmark) + `" w:name="` + documentDOCXBookmark(bookmark) + `"/>`)
	}
	x.run(title, "")
	if bookmark >= 0 {
		x.raw(`<w:bookmarkEnd w:id="` + strconv.Itoa(bookmark) + `"/>`)
	}
	x.raw(`</w:p>`)
	x.text("\n\n")
}

func documentDOCXBookmark(index int) string {
	if index == 0 {
		return "apix_overview"
	}
	return "apix_section_" + strconv.Itoa(index)
}

func (x *documentDOCXXML) contents(title string, bookmark, depth int) {
	x.paragraphStart("Contents", min(max(depth, 0), 3)*420, false)
	x.raw(`<w:hyperlink w:anchor="` + documentDOCXBookmark(bookmark) + `" w:history="1">`)
	x.run(title, "Hyperlink")
	x.raw(`</w:hyperlink></w:p>`)
	x.text("\n")
}

func (x *documentDOCXXML) metadata(label, value string) {
	x.paragraphStart("Metadata", 0, false)
	x.run(label+"：", "Strong")
	x.run(value, "")
	x.raw(`</w:p>`)
	x.text("\n\n")
}

func documentDOCXEntryTitles(entries []documentEntry) []string {
	titles := make([]string, len(entries))
	var numbers [3]int
	for i, entry := range entries {
		depth := min(max(entry.Depth, 0), 2)
		numbers[depth]++
		for j := depth + 1; j < len(numbers); j++ {
			numbers[j] = 0
		}
		parts := []string{"2"}
		for j := 0; j <= depth; j++ {
			if numbers[j] == 0 {
				numbers[j] = 1
			}
			parts = append(parts, strconv.Itoa(numbers[j]))
		}
		titles[i] = strings.Join(parts, ".") + " " + entry.Name
	}
	return titles
}

func documentDOCXCoverDate(date, language string) string {
	if len(date) != 10 {
		return date
	}
	if language == "en" {
		return date
	}
	month, _ := strconv.Atoi(date[5:7])
	months := [...]string{"", "一", "二", "三", "四", "五", "六", "七", "八", "九", "十", "十一", "十二"}
	if month < 1 || month > 12 {
		return date
	}
	digits := []rune("〇一二三四五六七八九")
	year := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return digits[r-'0']
		}
		return r
	}, date[:4])
	return year + "年" + months[month] + "月"
}

func (x *documentDOCXXML) section(end bool) {
	if !end {
		x.raw(`<w:p><w:pPr>`)
	}
	x.raw(`<w:sectPr><w:headerReference w:type="default" r:id="rIdHeader"/><w:footerReference w:type="default" r:id="rIdFooter"/><w:type w:val="nextPage"/><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1080" w:bottom="1440" w:left="1080" w:header="850" w:footer="992" w:gutter="0"/><w:pgNumType w:start="1"/><w:cols w:space="0" w:num="1"/><w:docGrid w:type="linesAndChars" w:linePitch="326" w:charSpace="0"/></w:sectPr>`)
	if !end {
		x.raw(`</w:pPr></w:p>`)
	}
}

func (x *documentDOCXXML) document(view documentView) {
	l := view.L
	titles := documentDOCXEntryTitles(view.Entries)
	n := len(view.Entries)
	x.raw(`<w:document xmlns:w="` + documentDOCXWordNS + `" xmlns:r="` + documentDOCXRelNS + `"><w:body>`)
	for range 6 {
		x.paragraph("CoverSpace", "")
	}
	x.paragraph("Title", fmt.Sprintf(l.WordTitle, view.Name))
	for range 13 {
		x.paragraph("CoverSpace", "")
	}
	x.paragraph("CoverDate", documentDOCXCoverDate(view.Date, l.Language))
	x.paragraphStart("UnnumberedHeading", 0, true)
	x.run(l.Revisions, "")
	x.raw(`</w:p>`)
	x.text("\n\n")
	revisions := make([]documentDOCXRow, 29)
	for i := range revisions {
		revisions[i].values = make([]string, 6)
	}
	x.table([]int{949, 1511, 1789, 2044, 1167, 1125}, []string{l.RevisionVersion, l.RevisionDate, l.RevisionLocation, l.RevisionDetails, l.RevisionAuthor, l.RevisionReviewer}, revisions, "Revisions")
	x.section(false)
	x.paragraph("UnnumberedHeading", l.Contents)
	x.raw(`<w:p><w:r><w:fldChar w:fldCharType="begin" w:dirty="true"/></w:r><w:r><w:instrText xml:space="preserve"> TOC \o "1-3" \h \z \u </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r></w:p>`)
	x.contents("1 "+l.Introduction, 0, 0)
	x.contents("1.1 "+l.Purpose, n+1, 1)
	x.contents("1.2 "+l.Scope, n+2, 1)
	x.contents("2 "+l.Interfaces, n+3, 0)
	for i, entry := range view.Entries {
		if x.err != nil {
			return
		}
		x.contents(titles[i], i+1, 1+min(max(entry.Depth, 0), 2))
	}
	x.contents("3 "+l.StatusCodes, n+4, 0)
	x.contents("4 "+l.Safety, n+5, 0)
	x.raw(`<w:p><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`)
	x.section(false)
	x.heading(1, "1 "+l.Introduction, 0, false)
	x.heading(2, "1.1 "+l.Purpose, n+1, false)
	x.paragraph("Normal", l.PurposeHelp)
	x.heading(2, "1.2 "+l.Scope, n+2, false)
	x.paragraph("Normal", fmt.Sprintf(l.ScopeHelp, view.Name))
	x.paragraph("Normal", view.Counts)
	if view.Notes != "" {
		x.paragraph("Normal", view.Notes)
	}
	x.paragraph("Hint", l.ExampleHelp)
	x.paragraph("Hint", l.FieldsHelp)
	if len(view.Variables) > 0 {
		x.paragraph("SectionLabel", l.Variables)
		x.paragraph("Normal", strings.Join(view.Variables, "\n"))
	}
	x.heading(1, "2 "+l.Interfaces, n+3, false)
	for _, base := range documentDOCXBaseURLs(view.Entries) {
		x.paragraph("Normal", "BASE_URL = "+base)
	}
	for i, entry := range view.Entries {
		if x.err != nil {
			return
		}
		x.heading(min(2+max(entry.Depth, 0), 3), titles[i], i+1, false)
		if entry.Folder {
			if entry.Notes != "" {
				x.paragraph("Normal", entry.Notes)
			}
			continue
		}
		x.metadata(l.EndpointURL, entry.URL)
		x.metadata(l.RequestMethod, entry.Method)
		notes := entry.ItemNotes
		if entry.Notes != "" {
			if notes != "" {
				notes += "\n"
			}
			notes += entry.Notes
		}
		x.metadata(l.RequestDescription, notes)
		auth := entry.Authentication
		if entry.Origin != "" {
			auth += " · " + entry.Origin
		}
		x.metadata(l.Authentication, auth)
		x.paragraph("SectionLabel", l.RequestHeaders+"：")
		x.parameterTable(view, documentDOCXParameterRows(entry.Headers, l.NotSpecified), true)
		x.paragraph("SectionLabel", l.RequestParameters+"：")
		rows := documentDOCXParameterRows(entry.Query, l.NotSpecified)
		rows = append(rows, documentDOCXParameterRows(entry.Form, l.NotSpecified)...)
		if entry.BodyMode == "json" || strings.Contains(strings.ToLower(entry.ContentType), "json") {
			rows = append(rows, documentDOCXJSONRows(entry.Body, l.NotSpecified, true)...)
		}
		x.parameterTable(view, rows, true)
		x.paragraph("SectionLabel", l.ResponseParameters+"：")
		var responseRows []documentDOCXRow
		if entry.Example && strings.Contains(strings.ToLower(entry.ExampleType), "json") {
			responseRows = documentDOCXJSONRows(entry.ExampleBody, "", false)
		}
		x.parameterTable(view, responseRows, false)
		x.paragraph("SectionLabel", l.RequestExample+"：")
		if entry.Body != "" || len(entry.Form) > 0 || entry.ContentType != "" || entry.BodyMode != "" && entry.BodyMode != "none" {
			x.metadata(l.BodyMode, entry.BodyMode)
			if entry.ContentType != "" {
				x.metadata(l.ContentType, entry.ContentType)
			}
		}
		if entry.Body != "" {
			x.code(entry.Body)
		} else if len(entry.Form) > 0 {
			var form []string
			for _, row := range entry.Form {
				form = append(form, row.Key+" = "+row.Value)
			}
			x.code(strings.Join(form, "\n"))
		}
		if entry.Curl != "" {
			x.paragraph("SectionLabel", l.Curl+"：")
			x.code(entry.Curl)
		}
		x.paragraph("SectionLabel", l.ResponseExample+"：")
		if entry.Example {
			x.metadata(l.Status, strconv.Itoa(entry.Status))
			if entry.ExampleType != "" {
				x.metadata(l.ContentType, entry.ExampleType)
			}
			x.code(entry.ExampleBody)
		} else {
			x.paragraph("Hint", l.NoExample)
		}
	}
	x.heading(1, "3 "+l.StatusCodes, n+4, false)
	x.paragraph("Hint", l.StatusCodesHelp)
	statuses := make(map[int]bool)
	for _, entry := range view.Entries {
		if entry.Example {
			statuses[entry.Status] = true
		}
	}
	codes := make([]int, 0, len(statuses))
	for code := range statuses {
		codes = append(codes, code)
	}
	sort.Ints(codes)
	var statusRows []documentDOCXRow
	for _, code := range codes {
		statusRows = append(statusRows, documentDOCXRow{values: []string{strconv.Itoa(code), http.StatusText(code)}})
	}
	x.table([]int{5298, 4448}, []string{l.Status, l.StatusMeaning}, statusRows, "Parameters")
	x.heading(1, "4 "+l.Safety, n+5, false)
	x.paragraph("Hint", l.Title)
	x.paragraph("Hint", l.Privacy)
	x.section(true)
	x.raw(`</w:body></w:document>`)
}

func documentDOCXBaseURLs(entries []documentEntry) []string {
	var bases []string
	seen := make(map[string]bool)
	for _, entry := range entries {
		if entry.Folder {
			continue
		}
		base := ""
		if parsed, err := url.Parse(entry.URL); err == nil && parsed.Host != "" && parsed.Scheme != "" {
			base = parsed.Scheme + "://" + parsed.Host
		} else if strings.HasPrefix(entry.URL, "{{") {
			if end := strings.Index(entry.URL, "}}"); end >= 0 {
				base = entry.URL[:end+2]
			}
		}
		if base != "" && !seen[base] {
			seen[base] = true
			bases = append(bases, base)
		}
	}
	return bases
}

type documentDOCXRow struct {
	values   []string
	disabled bool
}

func documentDOCXParameterRows(rows []documentRow, required string) []documentDOCXRow {
	result := make([]documentDOCXRow, 0, len(rows))
	for _, row := range rows {
		description := row.Description
		if row.State != "" {
			if description != "" {
				description += " · "
			}
			description += row.State
		}
		result = append(result, documentDOCXRow{values: []string{row.Key, row.Value, "String", required, description}, disabled: row.Disabled})
	}
	return result
}

func documentDOCXJSONRows(body, required string, request bool) []documentDOCXRow {
	if !json.Valid([]byte(body)) {
		return nil
	}
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		object = map[string]any{"$": value}
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := make([]documentDOCXRow, 0, len(keys))
	for _, key := range keys {
		value := object[key]
		typeName, example := "Null", "null"
		switch v := value.(type) {
		case string:
			typeName, example = "String", v
		case json.Number:
			typeName, example = "Number", v.String()
		case bool:
			typeName, example = "Boolean", strconv.FormatBool(v)
		case map[string]any:
			typeName, example = "Object", ""
		case []any:
			typeName, example = "Array", ""
		}
		values := []string{key, example, typeName}
		if request {
			values = append(values, required)
		}
		values = append(values, "")
		rows = append(rows, documentDOCXRow{values: values})
	}
	return rows
}

func (x *documentDOCXXML) parameterTable(view documentView, rows []documentDOCXRow, request bool) {
	l := view.L
	headers := []string{l.Name, l.FieldExample, l.FieldType}
	widths := []int{2712, 1923, 1532, 1627, 1952}
	if request {
		headers = append(headers, l.Required)
	} else {
		widths = []int{2712, 1922, 1561, 3551}
	}
	headers = append(headers, l.FieldDescription)
	x.table(widths, headers, rows, "Parameters")
	if len(rows) == 0 {
		x.paragraph("Hint", l.NoParameters)
	}
}

func (x *documentDOCXXML) code(text string) {
	x.table([]int{documentDOCXWidth}, nil, []documentDOCXRow{{values: []string{text}}}, "CodeTable")
}

func (x *documentDOCXXML) table(widths []int, headers []string, rows []documentDOCXRow, tableStyle string) {
	width := 0
	for _, w := range widths {
		width += w
	}
	x.raw(`<w:tbl><w:tblPr><w:tblStyle w:val="` + tableStyle + `"/><w:tblW w:w="` + strconv.Itoa(width) + `" w:type="dxa"/><w:jc w:val="center"/><w:tblLayout w:type="fixed"/></w:tblPr><w:tblGrid>`)
	for _, w := range widths {
		x.raw(`<w:gridCol w:w="` + strconv.Itoa(w) + `"/>`)
	}
	x.raw(`</w:tblGrid>`)
	row := func(values []string, header, disabled bool) {
		x.raw(`<w:tr><w:trPr><w:trHeight w:val="350" w:hRule="atLeast"/>`)
		if header {
			x.raw(`<w:tblHeader/><w:cantSplit/>`)
		}
		x.raw(`</w:trPr>`)
		for i, value := range values {
			x.raw(`<w:tc><w:tcPr><w:tcW w:w="` + strconv.Itoa(widths[i]) + `" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr>`)
			style := "TableText"
			if header {
				style = "TableHeader"
			} else if disabled {
				style = "TableDisabled"
			} else if tableStyle == "CodeTable" {
				style = "Code"
			} else if tableStyle == "Revisions" {
				style = "RevisionText"
			}
			x.paragraph(style, value)
			x.raw(`</w:tc>`)
		}
		x.raw(`</w:tr>`)
	}
	if len(headers) > 0 {
		row(headers, true, false)
	}
	for _, r := range rows {
		if x.err != nil {
			return
		}
		row(r.values, false, r.disabled)
	}
	x.raw(`</w:tbl>`)
	x.paragraph("TableGap", "")
}

func (x *documentDOCXXML) styles(language string) {
	x.raw(`<w:styles xmlns:w="` + documentDOCXWordNS + `"><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:eastAsia="宋体" w:cs="Times New Roman"/><w:color w:val="000000"/><w:sz w:val="24"/><w:szCs w:val="24"/><w:lang w:val="`)
	if language == "en" {
		x.raw("en-US")
	} else {
		x.raw("zh-CN")
	}
	x.raw(`" w:eastAsia="zh-CN"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:widowControl/><w:wordWrap w:val="0"/><w:spacing w:line="360" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>`)
	x.raw(`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:qFormat/><w:pPr><w:jc w:val="both"/></w:pPr></w:style>`)
	style := func(id, base, ppr, rpr string) {
		x.raw(`<w:style w:type="paragraph" w:styleId="` + id + `"><w:name w:val="` + id + `"/><w:basedOn w:val="` + base + `"/><w:next w:val="Normal"/><w:qFormat/><w:pPr>` + ppr + `</w:pPr><w:rPr>` + rpr + `</w:rPr></w:style>`)
	}
	song := `<w:rFonts w:ascii="宋体" w:hAnsi="宋体" w:eastAsia="宋体"/>`
	style("Title", "Normal", `<w:jc w:val="center"/><w:keepLines/><w:spacing w:line="360" w:lineRule="auto"/>`, song+`<w:b/><w:sz w:val="48"/><w:szCs w:val="48"/>`)
	style("CoverSpace", "Normal", `<w:jc w:val="center"/><w:spacing w:line="360" w:lineRule="exact"/>`, `<w:sz w:val="24"/>`)
	style("CoverDate", "Normal", `<w:jc w:val="center"/><w:spacing w:before="163" w:after="163" w:line="480" w:lineRule="auto"/>`, song+`<w:b/><w:sz w:val="44"/><w:szCs w:val="44"/>`)
	style("UnnumberedHeading", "Normal", `<w:jc w:val="center"/><w:keepNext/><w:spacing w:before="200" w:after="200"/>`, song+`<w:b/><w:sz w:val="30"/>`)
	for i, size := range []int{30, 28, 24} {
		style("Heading"+strconv.Itoa(i+1), "Normal", `<w:keepNext/><w:keepLines/><w:jc w:val="left"/><w:spacing w:before="200" w:after="200"/><w:outlineLvl w:val="`+strconv.Itoa(i)+`"/>`, song+`<w:b/><w:sz w:val="`+strconv.Itoa(size)+`"/>`)
	}
	style("SectionLabel", "Normal", `<w:keepNext/><w:ind w:left="482"/><w:spacing w:before="120" w:after="60"/>`, song+`<w:b/>`)
	style("Metadata", "Normal", `<w:ind w:left="482"/><w:spacing w:after="40"/>`, song)
	style("Hint", "Normal", `<w:spacing w:after="80"/>`, `<w:sz w:val="20"/>`)
	style("Contents", "Normal", `<w:jc w:val="left"/><w:spacing w:after="60"/>`, ``)
	style("Code", "Normal", `<w:jc w:val="left"/><w:spacing w:line="300" w:lineRule="auto"/>`, `<w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:eastAsia="宋体"/><w:noProof/><w:sz w:val="20"/>`)
	style("TableText", "Normal", `<w:jc w:val="left"/><w:spacing w:line="380" w:lineRule="auto"/>`, `<w:rFonts w:ascii="华文仿宋" w:hAnsi="华文仿宋" w:eastAsia="宋体"/><w:sz w:val="22"/>`)
	style("RevisionText", "TableText", `<w:spacing w:line="380" w:lineRule="exact"/>`, `<w:sz w:val="24"/>`)
	style("TableHeader", "TableText", `<w:jc w:val="center"/><w:keepNext/>`, `<w:b/>`)
	style("TableDisabled", "TableText", ``, `<w:i/>`)
	style("TableGap", "Normal", `<w:spacing w:after="30" w:line="60" w:lineRule="exact"/>`, `<w:sz w:val="2"/>`)
	style("Header", "Normal", `<w:jc w:val="right"/><w:spacing w:line="240" w:lineRule="auto"/>`, song+`<w:sz w:val="18"/>`)
	style("Footer", "Normal", `<w:jc w:val="center"/><w:spacing w:line="240" w:lineRule="auto"/>`, `<w:sz w:val="18"/>`)
	x.raw(`<w:style w:type="character" w:styleId="Strong"><w:name w:val="Strong"/><w:rPr><w:b/></w:rPr></w:style><w:style w:type="character" w:styleId="Hyperlink"><w:name w:val="Hyperlink"/><w:rPr><w:color w:val="000000"/></w:rPr></w:style>`)
	for _, table := range []struct{ id, color, size string }{{"Parameters", "212529", "8"}, {"CodeTable", "000000", "4"}, {"Revisions", "000000", "6"}} {
		x.raw(`<w:style w:type="table" w:styleId="` + table.id + `"><w:name w:val="` + table.id + `"/><w:tblPr><w:tblBorders>`)
		for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
			x.raw(`<w:` + side + ` w:val="single" w:sz="` + table.size + `" w:color="` + table.color + `"/>`)
		}
		padding := "50"
		if table.id == "Revisions" {
			padding = "0"
		}
		x.raw(`</w:tblBorders><w:tblCellMar><w:top w:w="` + padding + `" w:type="dxa"/><w:left w:w="80" w:type="dxa"/><w:bottom w:w="` + padding + `" w:type="dxa"/><w:right w:w="80" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style>`)
	}
	x.raw(`</w:styles>`)
}

const documentDOCXContentTypes = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/><Override PartName="/word/settings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"/><Override PartName="/word/header1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"/><Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/><Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/><Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/></Types>`

const documentDOCXPackageRels = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdDocument" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/><Relationship Id="rIdCore" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/><Relationship Id="rIdApp" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/></Relationships>`

const documentDOCXDocumentRels = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdStyles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/><Relationship Id="rIdSettings" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/settings" Target="settings.xml"/><Relationship Id="rIdHeader" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/header" Target="header1.xml"/><Relationship Id="rIdFooter" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer1.xml"/></Relationships>`
