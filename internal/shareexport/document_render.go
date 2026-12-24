package shareexport

import (
	"fmt"
	"html/template"
	"strconv"
	"strings"
)

// Dynamic content stays escaped; the document has no scripts or external assets.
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
:root{color-scheme:light;--ink:#172b42;--muted:#64748b;--line:#e1e7ef;--blue:#245cd6;--paper:#fff;--canvas:#f7f9fc;--soft:#edf3ff;--code:#f4f6fa;--mono:ui-monospace,SFMono-Regular,Consolas,"Liberation Mono",monospace}
*{box-sizing:border-box}html{scroll-padding-top:24px}body{margin:0;background:var(--paper);color:var(--ink);font:14px/1.7 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;overflow-wrap:anywhere}a{color:var(--blue);text-underline-offset:4px}a:focus-visible,summary:focus-visible{outline:2px solid var(--blue);outline-offset:4px}h1,h2,h3,p{margin:0}h1,h2,h3{line-height:1.35;letter-spacing:-.025em}h1{font-size:clamp(30px,3vw,42px);font-weight:750}h2{font-size:24px;font-weight:700}h3{font-size:15px;font-weight:650;margin:28px 0 12px;letter-spacing:0}p+p{margin-top:10px}
.layout{display:grid;grid-template-columns:264px minmax(0,1fr);max-width:1360px;margin:auto;min-height:100vh}nav{position:sticky;top:0;align-self:start;height:100vh;overflow-y:auto;background:var(--canvas);border-right:1px solid var(--line);padding:32px 20px}.brand{display:flex;align-items:center;gap:10px;padding:0 12px 30px;font-size:20px;font-weight:750;letter-spacing:-.04em}.brand-mark{display:grid;place-items:center;width:30px;height:30px;background:var(--blue);color:white;border-radius:8px;font:700 15px var(--mono)}.nav-title{font-size:11px;letter-spacing:.08em;color:var(--muted);padding:0 12px;margin-bottom:12px}.nav-name{font-size:13px;font-weight:600;padding:0 12px 14px}nav ol{list-style:none;padding:0;margin:0}nav li{margin:3px 0;padding-left:min(calc(var(--depth)*12px),48px)}nav a{display:flex;align-items:baseline;gap:8px;padding:7px 12px;border-radius:6px;text-decoration:none;color:var(--muted);font-size:13px;line-height:1.5}nav a:hover{color:var(--blue);background:var(--soft)}nav .nav-folder{font-weight:650;color:var(--ink)}main{min-width:0;padding:48px 56px 32px}header{padding-bottom:30px;border-bottom:1px solid var(--line);margin-bottom:32px}.eyebrow{color:var(--blue);font-size:11px;font-weight:700;letter-spacing:.12em;margin-bottom:12px}.counts{color:var(--muted);margin-top:12px;font-size:13px}.intro{margin-top:18px;max-width:72ch;color:var(--muted)}.note{white-space:pre-wrap;max-width:76ch}.hint{color:var(--muted);font-size:13px}.overview{margin-bottom:36px}.overview h2{font-size:18px}.overview .hint{margin-top:12px}.variables{display:flex;flex-wrap:wrap;gap:8px;list-style:none;padding:0;margin:0}.variables li{border:1px solid var(--line);padding:3px 10px;border-radius:5px;background:var(--canvas)}section{scroll-margin-top:24px}.endpoint{padding:32px 0 40px;border-top:1px solid var(--line)}section:target>.endpoint{border-top-color:var(--blue)}.endpoint h2{display:flex;align-items:baseline;gap:12px}.endpoint.folder{padding-bottom:22px;background:var(--canvas);padding:20px 24px;margin:24px 0;border:1px solid var(--line);border-radius:8px}.folder h2{font-size:19px}.folder .note{margin-top:10px}.endpoint .description{margin-top:16px;color:var(--muted)}.method{display:inline-block;flex-shrink:0;border-radius:4px;background:#eaf1ff;color:#245cd6;padding:3px 8px;font:700 11px/1.5 var(--mono);letter-spacing:0;white-space:nowrap}.method[data-method="POST"]{color:#14734a;background:#e8f6ee}.method[data-method="DELETE"]{color:#bd3546;background:#fcecef}.method[data-method="PUT"],.method[data-method="PATCH"]{color:#94620e;background:#fff5dd}.method[data-method="WS"],.method[data-method="WSS"],.method[data-method="GRPC"]{color:#7450ad;background:#f2ecfc}nav .method{font-size:9px;padding:1px 5px;min-width:36px;text-align:center}
.endpoint-url{display:flex;align-items:baseline;gap:14px;background:var(--canvas);border:1px solid var(--line);border-radius:6px;padding:13px 16px;margin-top:20px}.endpoint-url code{min-width:0;overflow-wrap:anywhere}.meta{display:flex;flex-wrap:wrap;gap:6px 28px;margin:14px 0 0;color:var(--muted);font-size:12px}.meta div{display:flex;gap:10px;min-width:0}.meta dt{font-weight:500}.meta dd{margin:0;overflow-wrap:anywhere}.body-meta{color:var(--muted);font-size:12px;margin:0 0 12px}code{font:12px/1.75 var(--mono)}pre{margin:0;max-width:100%;padding:18px 20px;border:1px solid var(--line);border-radius:7px;background:var(--code);white-space:pre-wrap;overflow-wrap:anywhere;tab-size:2}pre code{font-size:12px}.code-label{background:var(--ink);color:#dce6f4;padding:8px 18px;font:11px/1.6 var(--mono);border-radius:7px 7px 0 0}.code-label+pre{border-radius:0 0 7px 7px}.table{overflow-x:auto;border:1px solid var(--line);border-radius:7px}table{border-collapse:collapse;width:100%;font-size:12px;table-layout:fixed}th,td{padding:11px 14px;text-align:left;vertical-align:top;white-space:pre-wrap;overflow-wrap:anywhere;border-bottom:1px solid var(--line)}th{background:var(--canvas);color:var(--muted);font-size:11px;font-weight:600}th:first-child{width:22%}th:nth-child(2){width:30%}th:last-child{width:13%}td:first-child,td:nth-child(2){font-family:var(--mono);font-size:11px}tr:last-child td{border-bottom:0}.disabled{color:var(--muted);background:var(--canvas)}.state{font-size:11px;color:var(--muted)}.empty{padding:12px 16px;border-left:2px solid var(--line);background:var(--canvas)}footer{margin-top:12px;padding-top:24px;border-top:1px solid var(--line);color:var(--muted);font-size:12px}details{margin-top:16px}summary{cursor:pointer;font-weight:600;color:var(--ink)}.privacy{margin-top:12px;max-width:80ch}
@media(max-width:1000px){.layout{grid-template-columns:220px minmax(0,1fr)}main{padding:36px 32px}nav{padding:28px 14px}}
@media(max-width:760px){.layout{display:block}nav{position:static;height:auto;max-height:260px;border-right:0;border-bottom:1px solid var(--line);padding:20px}.brand{padding-bottom:14px}.nav-title,.nav-name{display:none}main{padding:28px 20px}h2{font-size:21px}.endpoint{padding:28px 0}.endpoint-url{padding:12px;gap:10px}.meta{gap:8px}th,td{padding:9px 8px}th:last-child{width:15%}.code-label,pre{padding-left:14px;padding-right:14px}}
@media print{@page{size:A4;margin:18mm}body{font-size:10pt}.layout{display:block}nav{position:static;height:auto;overflow:visible;background:none;border:0;padding:0 0 20px}.brand,.nav-name,.nav-title{display:none}nav ol{columns:2}nav a{padding:3px 0;font-size:9pt}main{padding:0}header{padding-bottom:20px}h1{font-size:28pt}h2{font-size:16pt}h3{font-size:11pt;break-after:avoid}.endpoint{padding:22px 0;break-inside:auto}.endpoint h2,.endpoint-url{break-after:avoid}thead{display:table-header-group}tr{break-inside:avoid}a{color:inherit;text-decoration:none}pre,table{font-size:9pt}.table{overflow:visible}footer details .privacy{display:block}summary{list-style:none}}
</style>
</head>
<body>
<div class="layout">
<nav aria-label="{{.L.Contents}}"><div class="brand"><span class="brand-mark">{A}</span>apix</div><h2 class="nav-title">{{.L.Contents}}</h2><p class="nav-name">{{.Name}}</p><ol><li><a href="#overview">{{.L.Overview}}</a></li>{{range .Entries}}<li style="--depth: {{.Depth}}"><a href="#{{.ID}}"{{if .Folder}} class="nav-folder"{{end}}>{{if .Method}}<span class="method" data-method="{{.Method}}">{{.Method}}</span>{{end}}<span>{{.Name}}</span></a></li>{{end}}</ol></nav>
<main>
<header><p class="eyebrow">API REFERENCE / {{.L.DocumentTitle}}</p><h1>{{.Name}}</h1><p class="counts">{{.Counts}}</p>{{if .Notes}}<p class="intro note">{{.Notes}}</p>{{end}}</header>
<section id="overview" class="overview"><h2>{{.L.Overview}}</h2><p class="hint">{{.L.ExampleHelp}}</p>{{if .Variables}}<h3>{{.L.Variables}}</h3><ul class="variables">{{range .Variables}}<li><code>{{.}}</code></li>{{end}}</ul>{{end}}</section>
{{range .Entries}}
<section id="{{.ID}}"><div class="endpoint{{if .Folder}} folder{{end}}"><h2>{{if .Method}}<span class="method" data-method="{{.Method}}">{{.Method}}</span>{{end}}<span>{{.Name}}</span></h2>
{{if or .Notes .ItemNotes}}<div class="description">{{if .ItemNotes}}<p class="note">{{.ItemNotes}}</p>{{end}}{{if .Notes}}<p class="note">{{.Notes}}</p>{{end}}</div>{{end}}
{{if not .Folder}}
<div class="endpoint-url"><code>{{.URL}}</code></div><dl class="meta"><div><dt>{{$.L.Method}}</dt><dd>{{.Method}}</dd></div><div><dt>{{$.L.Authentication}}</dt><dd>{{.Authentication}}{{if .Origin}} · {{.Origin}}{{end}}</dd></div></dl>
{{if .Query}}<h3>{{$.L.Query}}</h3>{{template "rows" (table $ .Query)}}{{end}}
{{if .Headers}}<h3>{{$.L.Headers}}</h3>{{template "rows" (table $ .Headers)}}{{end}}
{{if or .Body .Form .ContentType}}<h3>{{$.L.Body}}</h3><p class="body-meta">{{$.L.BodyMode}}: <code>{{.BodyMode}}</code>{{if .ContentType}} · {{$.L.ContentType}}: <code>{{.ContentType}}</code>{{end}}</p>
{{if .Body}}<pre><code>{{.Body}}</code></pre>{{end}}{{if .Form}}{{template "rows" (table $ .Form)}}{{end}}{{end}}
{{if .Curl}}<h3>{{$.L.Curl}}</h3><div class="code-label">cURL</div><pre><code>{{.Curl}}</code></pre>{{end}}
<h3>{{$.L.Response}}</h3>{{if .Example}}<p class="body-meta">{{$.L.Status}}: <strong>{{.Status}}</strong> · {{$.L.ContentType}}: <code>{{.ExampleType}}</code></p><pre><code>{{.ExampleBody}}</code></pre>{{else}}<p class="hint empty">{{$.L.NoExample}}</p>{{end}}
{{end}}</div></section>
{{end}}
<footer><span>apix · {{.L.DocumentTitle}}</span><details><summary>{{.L.Safety}}</summary><p class="privacy">{{.L.Privacy}}</p></details></footer>
</main></div>
</body></html>
{{define "rows"}}<div class="table"><table><thead><tr><th scope="col">{{.View.L.Name}}</th><th scope="col">{{.View.L.Value}}</th><th scope="col">{{.View.L.Description}}</th><th scope="col">{{.View.L.Enabled}}</th></tr></thead><tbody>{{range .Rows}}<tr{{if .Disabled}} class="disabled"{{end}}><td>{{.Key}}</td><td>{{.Value}}</td><td>{{.Description}}</td><td class="state">{{.State}}</td></tr>{{end}}</tbody></table></div>{{end}}
`))

// Character references prevent input from becoming Markdown or active HTML.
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

func documentCodeLanguage(contentType string) string {
	if strings.Contains(strings.ToLower(contentType), "json") {
		return "json"
	}
	return "text"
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
	code := func(s, language string) {
		fence := documentFence(s)
		write(fence + language + "\n" + s + "\n" + fence + "\n\n")
	}
	table := func(rows []documentRow) {
		write("| " + text(view.L.Name) + " | " + text(view.L.Value) + " | " + text(view.L.Description) + " | " + text(view.L.Enabled) + " |\n| :--- | :--- | :--- | :--- |\n")
		for _, row := range rows {
			write("| " + text(row.Key) + " | " + text(row.Value) + " | " + text(row.Description) + " | " + text(row.State) + " |\n")
		}
		write("\n")
	}
	heading := func(level int, title string) { write(strings.Repeat("#", level) + " " + text(title) + "\n\n") }
	heading(1, view.Name)
	write("> **apix · " + text(view.L.DocumentTitle) + "**  \n> " + text(view.Counts) + "\n\n")
	heading(2, view.L.Contents)
	write("- [" + text(view.L.Overview) + "](#overview)\n")
	for _, entry := range view.Entries {
		label := entry.Name
		if entry.Method != "" {
			label = entry.Method + " · " + label
		}
		write(strings.Repeat("  ", entry.Depth) + "- [" + text(label) + "](#" + entry.ID + ")\n")
	}
	write("\n---\n\n<a id=\"overview\"></a>\n\n")
	heading(2, view.L.Overview)
	if view.Notes != "" {
		paragraph(view.Notes)
	}
	paragraph(view.L.ExampleHelp)
	if len(view.Variables) > 0 {
		heading(3, view.L.Variables)
		for _, variable := range view.Variables {
			write("- " + text(variable) + "\n")
		}
		write("\n")
	}
	for _, entry := range view.Entries {
		write(fmt.Sprintf("---\n\n<a id=\"%s\"></a>\n\n", entry.ID))
		title := entry.Name
		if entry.Method != "" {
			title = entry.Method + " · " + title
		}
		heading(2, title)
		if entry.ItemNotes != "" {
			paragraph(entry.ItemNotes)
		}
		if entry.Notes != "" {
			paragraph(entry.Notes)
		}
		if entry.Folder {
			continue
		}
		write("| " + text(view.L.Name) + " | " + text(view.L.Value) + " |\n| :--- | :--- |\n")
		write("| " + text(view.L.Method) + " | " + text(entry.Method) + " |\n")
		authentication := entry.Authentication
		if entry.Origin != "" {
			authentication += " · " + entry.Origin
		}
		write("| " + text(view.L.Authentication) + " | " + text(authentication) + " |\n")
		write("\n")
		write("**" + text(view.L.URL) + "**\n\n")
		code(entry.URL, "text")
		for _, group := range []struct {
			label string
			rows  []documentRow
		}{{view.L.Query, entry.Query}, {view.L.Headers, entry.Headers}} {
			if len(group.rows) > 0 {
				heading(3, group.label)
				table(group.rows)
			}
		}
		if entry.Body != "" || len(entry.Form) > 0 || entry.ContentType != "" {
			heading(3, view.L.Body)
			paragraph(view.L.BodyMode + ": " + entry.BodyMode)
			if entry.ContentType != "" {
				paragraph(view.L.ContentType + ": " + entry.ContentType)
			}
			if entry.Body != "" {
				code(entry.Body, documentCodeLanguage(entry.ContentType))
			}
			if len(entry.Form) > 0 {
				table(entry.Form)
			}
		}
		if entry.Curl != "" {
			heading(3, view.L.Curl)
			code(entry.Curl, "bash")
		}
		heading(3, view.L.Response)
		if entry.Example {
			write("> **" + text(view.L.Status) + ": " + strconv.Itoa(entry.Status) + "** · " + text(entry.ExampleType) + "\n\n")
			code(entry.ExampleBody, documentCodeLanguage(entry.ExampleType))
		} else {
			write("> " + text(view.L.NoExample) + "\n\n")
		}
	}
	write("---\n\n")
	heading(2, view.L.Safety)
	paragraph(view.L.Title)
	write("> " + text(view.L.Privacy) + "\n")
	return err
}
