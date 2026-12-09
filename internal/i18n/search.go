package i18n

// Search holds the strings of the global search and command palette. Owned
// by the search PR.
type Search struct {
	Title, Placeholder, Field, Empty, Results       string
	SelectHint, OpenHint, CloseHint                 string
	Requests, Tabs, History, Environments, Commands string
	NewRequest, NewCollection, Import, Settings     string
	ToggleTheme, SwitchLanguage, Untitled           string
}

var searchZh = Search{
	Title: "搜索", Placeholder: "搜索接口、请求组或文档...", Field: "搜索接口与命令",
	Empty: "没有匹配的结果", Results: "搜索结果", SelectHint: "选择", OpenHint: "打开", CloseHint: "关闭",
	Requests: "请求组中的接口", Tabs: "已打开的标签页", History: "历史记录", Environments: "环境", Commands: "命令",
	NewRequest: "新建请求", NewCollection: "新建请求组", Import: "导入", Settings: "设置",
	ToggleTheme: "切换主题", SwitchLanguage: "切换语言", Untitled: "未命名请求",
}

var searchEn = Search{
	Title: "Search", Placeholder: "Search APIs, request groups or docs...", Field: "Search requests and commands",
	Empty: "No matching results", Results: "Search results", SelectHint: "Select", OpenHint: "Open", CloseHint: "Close",
	Requests: "Requests in request groups", Tabs: "Open tabs", History: "History", Environments: "Environments", Commands: "Commands",
	NewRequest: "New request", NewCollection: "New request group", Import: "Import", Settings: "Settings",
	ToggleTheme: "Toggle theme", SwitchLanguage: "Switch language", Untitled: "Untitled request",
}
