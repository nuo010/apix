package i18n

// Snippets holds the strings of the right rail and the code snippet panel.
type Snippets struct {
	InfoPanel, CodePanel, Title, Language, Copy, Wrap, Empty, View, Resize string
}

var snippetsZh = Snippets{
	Resize: "调整代码片段宽度", InfoPanel: "接口信息", CodePanel: "代码片段",
	Title: "代码片段", Language: "语言", Copy: "复制代码", Wrap: "自动换行",
	Empty: "填写 URL 后生成代码。", View: "代码内容",
}

var snippetsEn = Snippets{
	Resize: "Resize code snippets", InfoPanel: "Request info", CodePanel: "Code snippets",
	Title: "Code snippets", Language: "Language", Copy: "Copy code", Wrap: "Word wrap",
	Empty: "Enter a URL to generate code.", View: "Code content",
}
