package shareexport

import (
	"fmt"
	"html/template"
	"strconv"
	"strings"
)

// All dynamic HTML goes through html/template. There are deliberately no
// template.HTML/JS/CSS casts, external resources, or client-side scripts.
var documentHTML = template.Must(template.New("document").Funcs(template.FuncMap{
	"table": func(view documentView, rows []documentRow) any {
		return struct {
			View documentView
			Rows []documentRow
		}{view, rows}
	},
}).Parse(`<!doctype html>
<html lang="{{.L.Language}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src 'none'; font-src 'none'; connect-src 'none'; media-src 'none'; object-src 'none'; frame-src 'none'; base-uri 'none'; form-action 'none'">
<title>{{.Name}} — {{.L.Title}}</title>
<style>
:root{color-scheme:light;--ink:#18253a;--muted:#536278;--line:#dbe3ed;--blue:#155ccc;--paper:#fff;--code:#f3f6fa}
*{box-sizing:border-box}body{margin:0;background:var(--paper);color:var(--ink);font:15px/1.6 system-ui,sans-serif;overflow-wrap:anywhere}a{color:var(--blue)}header,main{max-width:1100px;margin:auto;padding:24px}header{border-bottom:1px solid var(--line)}h1,h2,h3{line-height:1.3}h1{margin:8px 0}h2{margin-top:0}.layout{display:grid;grid-template-columns:250px minmax(0,1fr);max-width:1400px;margin:auto}nav{padding:24px;border-right:1px solid var(--line)}nav ol{list-style:none;padding:0}nav li{padding:5px 0 5px calc(var(--depth)*12px)}nav a{text-decoration:none}main{width:100%;min-width:0}.note{white-space:pre-wrap}.hint{color:var(--muted);font-size:.92rem}.privacy{border-left:3px solid var(--blue);padding:12px 16px;background:var(--code)}section{border-bottom:1px solid var(--line);padding:24px 0;scroll-margin-top:16px}.method{display:inline-block;border-radius:5px;background:#e5efff;color:#164d9f;padding:3px 9px;font:bold .8rem ui-monospace,monospace;vertical-align:middle;margin-right:8px}.method[data-method="POST"]{color:#176340;background:#e6f5ec}.method[data-method="DELETE"]{color:#a12232;background:#ffe9eb}.method[data-method="PUT"],.method[data-method="PATCH"]{color:#845000;background:#fff2d8}pre{overflow:auto;max-width:100%;padding:16px;border:1px solid var(--line);border-radius:6px;background:var(--code);white-space:pre-wrap;overflow-wrap:anywhere}code{font:13px/1.6 ui-monospace,monospace}.table{overflow:auto}table{border-collapse:collapse;width:100%;font-size:14px}th,td{border:1px solid var(--line);padding:8px 10px;text-align:left;vertical-align:top;min-width:80px;white-space:pre-wrap}th{background:var(--code)}.disabled{color:var(--muted)}dl{display:grid;grid-template-columns:max-content minmax(0,1fr);gap:6px 16px}dt{font-weight:600}dd{margin:0}
@media(max-width:760px){.layout{display:block}nav{border-right:0;border-bottom:1px solid var(--line)}header,main,nav{padding:16px}dl{display:block}dd{margin-bottom:12px}}
@media print{body{font-size:10pt}header,main{max-width:none;padding:0}.layout{display:block}nav{border:0;padding:12px 0}nav ol{columns:2}section{break-inside:auto}h2,h3{break-after:avoid}pre,table{font-size:9pt}a{color:inherit;text-decoration:none}.privacy{background:none}}
</style>
</head>
<body>
<header><p class="hint">{{.L.Title}}</p><h1>{{.Name}}</h1><p>{{.Counts}}</p><p class="privacy">{{.L.Privacy}}</p><p class="hint">{{.L.ExampleHelp}}</p></header>
<div class="layout">
<nav aria-label="{{.L.Contents}}"><h2>{{.L.Contents}}</h2><ol><li><a href="#overview">{{.L.Overview}}</a></li>{{range .Entries}}<li style="--depth: {{.Depth}}"><a href="#{{.ID}}">{{if .Method}}<span class="method" data-method="{{.Method}}">{{.Method}}</span>{{end}}{{.Name}}</a></li>{{end}}</ol></nav>
<main>
<section id="overview"><h2>{{.L.Overview}}</h2>{{if .Notes}}<h3>{{.L.Description}}</h3><p class="note">{{.Notes}}</p>{{end}}{{if .Variables}}<h3>{{.L.Variables}}</h3><ul>{{range .Variables}}<li><code>{{.}}</code></li>{{end}}</ul>{{end}}</section>
{{range .Entries}}
<section id="{{.ID}}"><h2>{{if .Method}}<span class="method" data-method="{{.Method}}">{{.Method}}</span>{{end}}{{.Name}}</h2>
{{if or .Notes .ItemNotes}}<h3>{{$.L.Description}}</h3>{{if .ItemNotes}}<p class="note">{{.ItemNotes}}</p>{{end}}{{if .Notes}}<p class="note">{{.Notes}}</p>{{end}}{{end}}
{{if not .Folder}}
<dl><dt>{{$.L.Method}}</dt><dd><code>{{.Method}}</code></dd><dt>{{$.L.URL}}</dt><dd><code>{{.URL}}</code></dd><dt>{{$.L.Authentication}}</dt><dd>{{.Authentication}}{{if .Origin}} · {{.Origin}}{{end}}</dd></dl>
{{if .Query}}<h3>{{$.L.Query}}</h3>{{template "rows" (table $ .Query)}}{{end}}
{{if .Headers}}<h3>{{$.L.Headers}}</h3>{{template "rows" (table $ .Headers)}}{{end}}
<h3>{{$.L.Body}}</h3><p>{{$.L.BodyMode}}: <code>{{.BodyMode}}</code>{{if .ContentType}} · {{$.L.ContentType}}: <code>{{.ContentType}}</code>{{end}}</p>
{{if .Body}}<pre><code>{{.Body}}</code></pre>{{end}}{{if .Form}}{{template "rows" (table $ .Form)}}{{end}}
{{if .Curl}}<h3>{{$.L.Curl}}</h3><pre><code>{{.Curl}}</code></pre>{{end}}
<h3>{{$.L.Response}}</h3>{{if .Example}}<dl><dt>{{$.L.Status}}</dt><dd>{{.Status}}</dd><dt>{{$.L.ContentType}}</dt><dd>{{.ExampleType}}</dd></dl><pre><code>{{.ExampleBody}}</code></pre>{{else}}<p class="hint">{{$.L.NoExample}}</p>{{end}}
{{end}}</section>
{{end}}
</main></div>
</body></html>
{{define "rows"}}<div class="table"><table><thead><tr><th>{{.View.L.Name}}</th><th>{{.View.L.Value}}</th><th>{{.View.L.Description}}</th><th>{{.View.L.Enabled}}</th></tr></thead><tbody>{{range .Rows}}<tr{{if .Disabled}} class="disabled"{{end}}><td>{{.Key}}</td><td>{{.Value}}</td><td>{{.Description}}</td><td>{{.State}}</td></tr>{{end}}</tbody></table></div>{{end}}
`))

// Encode ASCII punctuation as character references rather than permitting
// Markdown syntax or raw HTML. This also disables bare-URL auto-link extensions.
// References are decoded as text by Markdown renderers, not reparsed as markup.
func documentMarkdownText(s string) string {
	var out strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			out.WriteByte(' ')
		case r < ' ' || r == 127:
			continue
		case r < 128 && !asciiAlphanumeric(r) && r != ' ':
			out.WriteString("&#" + strconv.Itoa(int(r)) + ";")
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

func documentFence(s string) string {
	longest, run := 0, 0
	for _, c := range s {
		if c == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(3, longest+1))
}

func documentWriteMarkdown(out *documentWriter, view documentView) error {
	var err error
	write := func(s string) {
		if err == nil {
			_, err = out.WriteString(s)
		}
	}
	text := documentMarkdownText
	paragraph := func(s string) {
		for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
			write(text(line) + "  \n")
		}
		write("\n")
	}
	code := func(s string) {
		fence := documentFence(s)
		write(fence + "text\n")
		write(s)
		write("\n" + fence + "\n\n")
	}
	table := func(rows []documentRow) {
		write("| " + text(view.L.Name) + " | " + text(view.L.Value) + " | " + text(view.L.Description) + " | " + text(view.L.Enabled) + " |\n| --- | --- | --- | --- |\n")
		for _, row := range rows {
			write("| " + text(row.Key) + " | " + text(row.Value) + " | " + text(row.Description) + " | " + text(row.State) + " |\n")
		}
		write("\n")
	}
	heading := func(level int, title string) { write(strings.Repeat("#", min(level, 6)) + " " + text(title) + "\n\n") }
	heading(1, view.Name)
	paragraph(view.L.Title)
	paragraph(view.Counts)
	paragraph(view.L.Privacy)
	paragraph(view.L.ExampleHelp)
	heading(2, view.L.Contents)
	write("- [" + text(view.L.Overview) + "](#overview)\n")
	for _, entry := range view.Entries {
		label := entry.Name
		if entry.Method != "" {
			label = entry.Method + " " + label
		}
		write(strings.Repeat("  ", entry.Depth) + "- [" + text(label) + "](#" + entry.ID + ")\n")
	}
	write("\n<a id=\"overview\"></a>\n\n")
	heading(2, view.L.Overview)
	if view.Notes != "" {
		heading(3, view.L.Description)
		paragraph(view.Notes)
	}
	if len(view.Variables) > 0 {
		heading(3, view.L.Variables)
		for _, variable := range view.Variables {
			write("- " + text(variable) + "\n")
		}
		write("\n")
	}
	for _, entry := range view.Entries {
		write(fmt.Sprintf("<a id=\"%s\"></a>\n\n", entry.ID))
		title := entry.Name
		if entry.Method != "" {
			title = entry.Method + " " + title
		}
		heading(2+entry.Depth, title)
		if entry.ItemNotes != "" || entry.Notes != "" {
			heading(3+entry.Depth, view.L.Description)
			if entry.ItemNotes != "" {
				paragraph(entry.ItemNotes)
			}
			if entry.Notes != "" {
				paragraph(entry.Notes)
			}
		}
		if entry.Folder {
			continue
		}
		paragraph(view.L.Method + ": " + entry.Method)
		paragraph(view.L.URL)
		code(entry.URL)
		paragraph(view.L.Authentication + ": " + entry.Authentication)
		if entry.Origin != "" {
			paragraph(entry.Origin)
		}
		for _, group := range []struct {
			label string
			rows  []documentRow
		}{{view.L.Query, entry.Query}, {view.L.Headers, entry.Headers}} {
			if len(group.rows) > 0 {
				heading(3+entry.Depth, group.label)
				table(group.rows)
			}
		}
		heading(3+entry.Depth, view.L.Body)
		paragraph(view.L.BodyMode + ": " + entry.BodyMode)
		if entry.ContentType != "" {
			paragraph(view.L.ContentType + ": " + entry.ContentType)
		}
		if entry.Body != "" {
			code(entry.Body)
		}
		if len(entry.Form) > 0 {
			table(entry.Form)
		}
		if entry.Curl != "" {
			heading(3+entry.Depth, view.L.Curl)
			code(entry.Curl)
		}
		heading(3+entry.Depth, view.L.Response)
		if entry.Example {
			paragraph(fmt.Sprintf("%s: %d", view.L.Status, entry.Status))
			paragraph(view.L.ContentType + ": " + entry.ExampleType)
			code(entry.ExampleBody)
		} else {
			paragraph(view.L.NoExample)
		}
	}
	return err
}
