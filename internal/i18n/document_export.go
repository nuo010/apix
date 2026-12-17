package i18n

type DocumentExport struct {
	Title, EntryHelp, Format, HTML, Markdown, HTMLHelp, MarkdownHelp    string
	Word, WordHelp, WordPreview, DocumentTitle, Safety                  string
	Privacy, Confirm, Save, Saved, Building, Preview, Counts            string
	Empty, Invalid, Limit, SaveFailed, ExampleFailed                    string
	Contents, Overview, Description, Method, URL, Authentication        string
	Inherited, NoAuth, Query, Headers, Body, BodyMode, Variables        string
	Name, Value, Enabled, Disabled, Curl, Response, Status              string
	ContentType, FileOmitted, NoExample, ExampleHelp, Language          string
	WordTitle, Revisions, RevisionVersion, RevisionDate                 string
	RevisionLocation, RevisionDetails, RevisionAuthor, RevisionReviewer string
	Introduction, Purpose, PurposeHelp, Scope, ScopeHelp                string
	Interfaces, EndpointURL, RequestMethod, RequestDescription          string
	RequestHeaders, RequestParameters, ResponseParameters               string
	RequestExample, ResponseExample, StatusCodes, StatusMeaning         string
	FieldExample, FieldType, FieldDescription, Required, NotSpecified   string
	FieldsHelp, NoParameters, StatusCodesHelp                           string
}

func DocumentExportFor(lang Lang) DocumentExport {
	if lang == En {
		return DocumentExport{
			Title: "Export offline API docs", EntryHelp: "Export this saved request group or folder as a standalone HTML, Markdown or Word document.",
			Word: "Word document (.docx)", WordHelp: "An editable Word document following the interface specification template, with a cover, revision records, contents and tables.",
			WordTitle: "%s API Specification", Revisions: "Document revision records", RevisionVersion: "Version", RevisionDate: "Date",
			RevisionLocation: "Revision location (section / paragraph)", RevisionDetails: "Reason for revision and description of changes", RevisionAuthor: "Revised by", RevisionReviewer: "Reviewed by",
			Introduction: "Introduction", Purpose: "Purpose", PurposeHelp: "This document describes the interfaces to support development, integration, testing and maintenance.",
			Scope: "Scope", ScopeHelp: "This document provides guidance for system feature development, system testing, operations and maintenance for “%s”.",
			Interfaces: "Interface specifications", EndpointURL: "Endpoint URL", RequestMethod: "Request method", RequestDescription: "Interface description",
			RequestHeaders: "Request headers", RequestParameters: "Request parameters", ResponseParameters: "Response parameters",
			RequestExample: "Request example", ResponseExample: "Response example", StatusCodes: "Status code conventions", StatusMeaning: "Meaning",
			FieldExample: "Example", FieldType: "Type", FieldDescription: "Description", Required: "Required", NotSpecified: "Not specified",
			FieldsHelp:   "Types are derived from saved examples. Saved definitions do not contain required flags; “Not specified” does not mean optional. Disabled rows are labeled in the description.",
			NoParameters: "No parameters could be extracted.", StatusCodesHelp: "Only HTTP status codes from saved responses are listed. The business status code contract must be completed manually.",
			WordPreview: "Word content preview", DocumentTitle: "API documentation", Safety: "Review before sharing",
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
		Title: "导出离线接口文档", EntryHelp: "将已保存的请求组或文件夹导出为独立的 HTML、Markdown 或 Word 文档。",
		Word: "Word 文档（.docx）", WordHelp: "遵循接口说明书模板的可编辑 Word 文档，包含封面、文件修订记录、目录和表格。",
		WordTitle: "%s接口说明书", Revisions: "文件修订记录", RevisionVersion: "版本", RevisionDate: "日期",
		RevisionLocation: "修订位置（章节/段落）", RevisionDetails: "修订原因与修订情况描述", RevisionAuthor: "修订人", RevisionReviewer: "复核人",
		Introduction: "引言", Purpose: "编写目的", PurposeHelp: "本文档用于说明接口，支持系统开发、联调、测试和维护工作。",
		Scope: "使用范围", ScopeHelp: "本文档适用于指导《%s》的系统功能开发、系统测试、运维等工作。",
		Interfaces: "接口说明", EndpointURL: "接口地址", RequestMethod: "请求方式", RequestDescription: "接口描述",
		RequestHeaders: "请求协议头", RequestParameters: "请求参数", ResponseParameters: "响应参数",
		RequestExample: "请求示例", ResponseExample: "响应示例", StatusCodes: "状态码约定", StatusMeaning: "含义",
		FieldExample: "示例", FieldType: "类型", FieldDescription: "描述", Required: "必填", NotSpecified: "未标注",
		FieldsHelp:   "类型根据已保存的示例推导。已保存的定义不包含必填标记，“未标注”不代表可选；禁用行会在描述中标注。",
		NoParameters: "无可提取的参数。", StatusCodesHelp: "仅列出已保存响应中的 HTTP 状态码，业务状态码约定需手动补充。",
		WordPreview: "Word 内容预览", DocumentTitle: "接口参考文档", Safety: "分享前检查",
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
