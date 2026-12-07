package i18n

// VarPanel holds the strings of the workbench variables panel.
type VarPanel struct {
	Rail         string
	Title        string
	All          string
	Used         string
	Refresh      string
	Refreshed    string
	Collapse     string
	Env          string
	Collection   string
	Global       string
	Builtins     string
	EmptyUsed    string
	Copied       string
	CopyValue    string
	CopyToken    string
	DTimestamp   string
	DTimestampMs string
	DIso         string
	DRandomInt   string
	DUUID        string
	DGUID        string
	DBool        string
	DHex         string
	DAlpha       string
}

var varPanelZh = VarPanel{
	Rail:         "变量",
	Title:        "请求中的变量",
	All:          "所有变量",
	Used:         "使用中",
	Refresh:      "刷新",
	Refreshed:    "变量已刷新",
	Collapse:     "关闭变量面板",
	Env:          "环境变量",
	Collection:   "请求组变量",
	Global:       "全局变量",
	Builtins:     "内置函数",
	EmptyUsed:    "当前请求未使用任何变量",
	Copied:       "已复制",
	CopyValue:    "点击复制值",
	CopyToken:    "点击复制 {{引用}}",
	DTimestamp:   "当前时间戳（秒）",
	DTimestampMs: "当前时间戳（毫秒）",
	DIso:         "ISO 8601 格式的当前 UTC 时间",
	DRandomInt:   "随机整数（0-1000）",
	DUUID:        "生成随机 UUID",
	DGUID:        "生成全局唯一标识（UUID v4）",
	DBool:        "随机布尔值（true/false）",
	DHex:         "随机十六进制颜色（#rrggbb）",
	DAlpha:       "随机小写字母或数字",
}

var varPanelEn = VarPanel{
	Rail:         "Variables",
	Title:        "Variables in request",
	All:          "All variables",
	Used:         "In use",
	Refresh:      "Refresh",
	Refreshed:    "Variables refreshed",
	Collapse:     "Close variables panel",
	Env:          "Environment variables",
	Collection:   "Request group variables",
	Global:       "Global variables",
	Builtins:     "Built-in functions",
	EmptyUsed:    "The current request uses no variables",
	Copied:       "Copied",
	CopyValue:    "Click to copy value",
	CopyToken:    "Click to copy {{reference}}",
	DTimestamp:   "Current timestamp (seconds)",
	DTimestampMs: "Current timestamp (milliseconds)",
	DIso:         "Current UTC time in ISO 8601",
	DRandomInt:   "Random integer (0-1000)",
	DUUID:        "Random UUID",
	DGUID:        "Globally unique identifier (UUID v4)",
	DBool:        "Random boolean (true/false)",
	DHex:         "Random hex color (#rrggbb)",
	DAlpha:       "Random lowercase letter or digit",
}
