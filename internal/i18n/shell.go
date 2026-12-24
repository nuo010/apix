package i18n

// Shell holds the strings of the window shell: the navigation rail and the
// page names. Owned by the shell (app.go); feature PRs do not edit it.
type Shell struct {
	// Rail items.
	APIs, Collections, Environments, Settings string
	// Titlebar navigation items.
	Workbench, History, Ready string
	// Accessible names of the navigation regions.
	RailLabel, NavLabel, SidebarLabel, SplitLabel string
	// RailHint tells the user how to reach the rail's context menu.
	RailHint string
}

var shellZh = Shell{
	APIs: "接口", Collections: "文件夹", Environments: "环境", Settings: "设置",
	Workbench: "工作台", History: "历史记录", Ready: "就绪",
	RailLabel: "主导航", NavLabel: "页面导航", SidebarLabel: "调整侧栏宽度", SplitLabel: "调整请求与响应高度",
	RailHint: "右键可隐藏或自定义",
}

var shellEn = Shell{
	APIs: "APIs", Collections: "Folders", Environments: "Environments", Settings: "Settings",
	Workbench: "Workbench", History: "History", Ready: "Ready",
	RailLabel: "Main navigation", NavLabel: "Page navigation", SidebarLabel: "Resize sidebar", SplitLabel: "Resize request and response",
	RailHint: "Right-click to hide or customize",
}
