package i18n

type DocumentExport struct {
	Title, EntryHelp, Format, HTML, Markdown, HTMLHelp, MarkdownHelp string
	Privacy, Confirm, Save, Saved, Building, Preview, Counts         string
	Empty, Invalid, Limit, SaveFailed, ExampleFailed                 string
	Contents, Overview, Description, Method, URL, Authentication     string
	Inherited, NoAuth, Query, Headers, Body, BodyMode, Variables     string
	Name, Value, Enabled, Disabled, Curl, Response, Status           string
	ContentType, FileOmitted, NoExample, ExampleHelp, Language       string
}

func DocumentExportFor(lang Lang) DocumentExport {
	if lang == En {
		return DocumentExport{
			Title: "Export offline API docs", EntryHelp: "Export this saved request group or folder as a standalone HTML or Markdown document.",
			Format: "Document format", HTML: "HTML document", Markdown: "Markdown document",
			HTMLHelp:     "A single HTML file with navigation and styling. Opens offline without external resources.",
			MarkdownHelp: "A Markdown file with navigation, parameter tables and code examples.",
			Privacy:      "Uses saved requests only; never sends requests or runs scripts. Auth credentials, common sensitive fields and local file paths are hidden; variable values are not exported. Names, URL paths, notes and bodies may still contain private data. Review before sharing.",
			Confirm:      "I reviewed the document and checked for private data", Save: "Save document", Saved: "API documentation exported",
			Building: "Preparing document…", Preview: "Document source preview", Counts: "%d requests · %d saved response examples",
			Empty: "There are no saved requests in this scope.", Invalid: "Could not generate documentation from this request group.",
			Limit:      "The documentation exceeds the size or structure limit. Export a smaller folder.",
			SaveFailed: "Could not save the document. Check the destination and retry.", ExampleFailed: "Could not read a saved response example. The document was not exported.",
			Contents: "Contents", Overview: "Overview", Description: "Description", Method: "Method", URL: "URL", Authentication: "Authentication",
			Inherited: "Inherited from %s", NoAuth: "No authentication", Query: "Query parameters", Headers: "Request headers", Body: "Request body", BodyMode: "Body mode", Variables: "Variables (values omitted)",
			Name: "Name", Value: "Value / example", Enabled: "Enabled", Disabled: "Disabled", Curl: "cURL example", Response: "Saved response example", Status: "Status",
			ContentType: "Content-Type", FileOmitted: "[Local file omitted]", NoExample: "No saved response example.", ExampleHelp: "Fill in variables and credentials before using code examples. Responses are saved examples, not live results.", Language: "en",
		}
	}
	return DocumentExport{
		Title: "导出离线接口文档", EntryHelp: "将已保存的请求组或文件夹导出为独立的 HTML 或 Markdown 文档。",
		Format: "文档格式", HTML: "HTML 文档", Markdown: "Markdown 文档",
		HTMLHelp:     "单个 HTML 文件，自带导航和样式，无需联网即可打开。",
		MarkdownHelp: "包含目录、参数表和代码示例的 Markdown 文件。",
		Privacy:      "仅使用已保存的请求，不发送请求、不执行脚本。隐藏认证凭据、常见敏感字段和本地文件路径，不导出变量值。名称、URL 路径、备注及正文仍可能含有私密信息，分享前请检查。",
		Confirm:      "我已检查文档，确认没有需要保密的信息", Save: "保存文档", Saved: "接口文档已导出",
		Building: "正在生成文档…", Preview: "文档源码预览", Counts: "%d 个请求 · %d 个已保存的响应示例",
		Empty: "此范围内没有已保存的请求。", Invalid: "无法从该请求组生成接口文档。",
		Limit:      "文档超出大小或结构限制，请选择较小的文件夹导出。",
		SaveFailed: "未能保存文档，请检查目标位置后重试。", ExampleFailed: "无法读取已保存的响应示例，未导出文档。",
		Contents: "目录", Overview: "概览", Description: "说明", Method: "方法", URL: "URL", Authentication: "认证方式",
		Inherited: "继承自 %s", NoAuth: "无认证", Query: "查询参数", Headers: "请求头", Body: "请求体", BodyMode: "正文类型", Variables: "变量（不包含值）",
		Name: "名称", Value: "值 / 示例", Enabled: "启用", Disabled: "禁用", Curl: "cURL 示例", Response: "已保存的响应示例", Status: "状态码",
		ContentType: "Content-Type", FileOmitted: "[已省略本地文件]", NoExample: "暂无已保存的响应示例。", ExampleHelp: "使用代码示例前请填写变量及凭据。响应来自已保存的示例，不代表实时结果。", Language: "zh-CN",
	}
}
