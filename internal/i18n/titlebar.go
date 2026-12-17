package i18n

// Titlebar holds the window controls' accessible strings.
type Titlebar struct {
	Title, Minimize, Maximize, Restore, Close                                             string
	LightTheme, DarkTheme, NewRequestTab                                                  string
	File, Language, Theme, Settings, Plugins, Help, About                                 string
	ExportAllCollections, ExportAllEnvironments, Logs, Quit                               string
	GeneralSettings, RequestSettings, ResponseSettings, DataSettings, IntegrationSettings string
	LightAppearance, DarkAppearance, Changelog, AboutApp, PluginsUnavailable              string
	NativeExportWarning, ExportFinished                                                   string
}

var titlebarZh = Titlebar{
	Title: "标题栏", Minimize: "最小化", Maximize: "最大化", Restore: "还原", Close: "关闭",
	LightTheme: "切换到浅色主题", DarkTheme: "切换到深色主题", NewRequestTab: "打开新请求标签页",
	File: "文件", Language: "语言", Theme: "主题", Settings: "设置", Plugins: "插件", Help: "帮助", About: "关于",
	ExportAllCollections: "导出全部集合", ExportAllEnvironments: "导出全部环境变量", Logs: "网络日志", Quit: "退出",
	GeneralSettings: "通用设置", RequestSettings: "请求设置", ResponseSettings: "响应设置", DataSettings: "数据设置", IntegrationSettings: "集成设置",
	LightAppearance: "浅色主题", DarkAppearance: "暗色主题", Changelog: "更新日志", AboutApp: "关于 apix", PluginsUnavailable: "暂不支持插件",
	NativeExportWarning: "导出已保存的原生 JSON 文件并打包为 ZIP，不包含未保存的编辑。文件包含认证凭据和变量值，请妥善保管，不要公开分享。导出的 JSON 解压后可逐个导入；集合私有环境保留所属集合目录。",
	ExportFinished:      "导出完成",
}

var titlebarEn = Titlebar{
	Title: "Title bar", Minimize: "Minimize", Maximize: "Maximize", Restore: "Restore", Close: "Close",
	LightTheme: "Switch to light theme", DarkTheme: "Switch to dark theme", NewRequestTab: "Open a new request tab",
	File: "File", Language: "Language", Theme: "Theme", Settings: "Settings", Plugins: "Plugins", Help: "Help", About: "About",
	ExportAllCollections: "Export all collections", ExportAllEnvironments: "Export all environments", Logs: "Network log", Quit: "Quit",
	GeneralSettings: "General settings", RequestSettings: "Request settings", ResponseSettings: "Response settings", DataSettings: "Data settings", IntegrationSettings: "Integration settings",
	LightAppearance: "Light theme", DarkAppearance: "Dark theme", Changelog: "Changelog", AboutApp: "About apix", PluginsUnavailable: "Plugins are not supported yet",
	NativeExportWarning: "Export saved native JSON files in a ZIP archive, excluding unsaved edits. Files contain credentials and variable values. Keep them private. Extract the ZIP to import JSON files individually; collection-local environments retain their collection directory.",
	ExportFinished:      "Export complete",
}
