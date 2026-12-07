package i18n

// MockServer holds UI copy for the built-in Mock Server manager.
type MockServer struct {
	Title          string
	NewServer      string
	ServerName     string
	Host           string
	Port           string
	APIKey         string
	APIKeyHint     string
	CORS           string
	DefaultDelayMs string
	GlobalScript   string
	Start          string
	Stop           string
	Running        string
	Stopped        string
	Save           string
	Delete         string
	CopyCLI        string
	Copied         string
	Routes         string
	AddRoute       string
	RouteName      string
	Method         string
	Path           string
	MatchBody      string
	ResponseStatus string
	ResponseBody   string
	RouteScript    string
	LinkedCols     string
	CallLogs       string
	RefreshLogs    string
	ClearLogs      string
	NoServers      string
	NoLogs         string
	Saved          string
}

// MCP holds UI copy for the built-in MCP Server integration panel.
type MCP struct {
	Title       string
	Description string
	CopyConfig  string
	Copied      string
	ToolsLabel  string
	StdioHint   string
}

// Functional holds UI copy for cross-collection functional test suites.
type Functional struct {
	Title          string
	NewSuite       string
	SuiteName      string
	Description    string
	Environment    string
	NoEnvironment  string
	Bail           string
	CookieSession  string
	Save           string
	Delete         string
	Run            string
	Running        string
	CopyCLI        string
	Copied         string
	Steps          string
	AddStep        string
	PickCollection string
	PickRequest    string
	RemoveStep     string
	Results        string
	Assertions     string
	Passed         string
	Failed         string
	Skipped        string
	NoSuites       string
	NoSteps        string
	NoResults      string
}

var mockServerZh = MockServer{
	Title:          "Mock 服务",
	NewServer:      "新建 Mock 服务",
	ServerName:     "服务名称",
	Host:           "监听地址",
	Port:           "端口",
	APIKey:         "访问密钥 (x-api-key)",
	APIKeyHint:     "留空则不校验密钥",
	CORS:           "启用 CORS",
	DefaultDelayMs: "默认延迟 (ms)",
	GlobalScript:   "全局 Code Mock 脚本 (JS)",
	Start:          "启动",
	Stop:           "停止",
	Running:        "运行中",
	Stopped:        "已停止",
	Save:           "保存配置",
	Delete:         "删除服务",
	CopyCLI:        "复制无头启动命令",
	Copied:         "已复制",
	Routes:         "路由规则",
	AddRoute:       "添加路由",
	RouteName:      "路由名称",
	Method:         "方法",
	Path:           "路径 (支持 :param)",
	MatchBody:      "匹配请求体 (可选)",
	ResponseStatus: "响应状态码",
	ResponseBody:   "响应体",
	RouteScript:    "路由 Code Mock 脚本 (JS)",
	LinkedCols:     "关联请求组",
	CallLogs:       "调用日志",
	RefreshLogs:    "刷新日志",
	ClearLogs:      "清空日志",
	NoServers:      "暂无 Mock 服务，点击上方按钮新建。",
	NoLogs:         "暂无调用记录。",
	Saved:          "Mock 配置已保存",
}

var mockServerEn = MockServer{
	Title:          "Mock Server",
	NewServer:      "New Mock Server",
	ServerName:     "Server Name",
	Host:           "Host",
	Port:           "Port",
	APIKey:         "API Key (x-api-key)",
	APIKeyHint:     "Leave empty to disable auth",
	CORS:           "Enable CORS",
	DefaultDelayMs: "Default Delay (ms)",
	GlobalScript:   "Global Code Mock Script (JS)",
	Start:          "Start",
	Stop:           "Stop",
	Running:        "Running",
	Stopped:        "Stopped",
	Save:           "Save Config",
	Delete:         "Delete Server",
	CopyCLI:        "Copy Headless CLI",
	Copied:         "Copied",
	Routes:         "Routes",
	AddRoute:       "Add Route",
	RouteName:      "Route Name",
	Method:         "Method",
	Path:           "Path (supports :param)",
	MatchBody:      "Match Body (optional)",
	ResponseStatus: "Status Code",
	ResponseBody:   "Response Body",
	RouteScript:    "Route Code Mock Script (JS)",
	LinkedCols:     "Linked Request groups",
	CallLogs:       "Call Logs",
	RefreshLogs:    "Refresh Logs",
	ClearLogs:      "Clear Logs",
	NoServers:      "No Mock Servers yet. Click New Mock Server to create one.",
	NoLogs:         "No calls recorded yet.",
	Saved:          "Mock config saved",
}

var mcpZh = MCP{
	Title:       "MCP 服务 (AI 客户端集成)",
	Description: "通过标准 STDIO JSON-RPC 2.0 接入 Codex、Claude Desktop、Cursor 等本地 AI 客户端，只读发现请求组/环境（不暴露变量明文）并受控执行请求。",
	CopyConfig:  "复制 MCP 客户端配置",
	Copied:      "已复制 MCP 配置",
	ToolsLabel:  "内置工具：list_workspaces, list_collections, list_environments, list_requests, run_request, run_collection",
	StdioHint:   "命令入口：apix-mcp --data-dir <目录>",
}

var mcpEn = MCP{
	Title:       "MCP Server (AI Client Integration)",
	Description: "Connect Codex, Claude Desktop, or Cursor over standard STDIO JSON-RPC 2.0 to discover request groups/environments (without leaking secrets) and run requests.",
	CopyConfig:  "Copy MCP Client Config",
	Copied:      "MCP config copied",
	ToolsLabel:  "Tools: list_workspaces, list_collections, list_environments, list_requests, run_request, run_collection",
	StdioHint:   "Entrypoint: apix-mcp --data-dir <dir>",
}

var functionalZh = Functional{
	Title:          "功能测试",
	NewSuite:       "新建测试套件",
	SuiteName:      "套件名称",
	Description:    "描述",
	Environment:    "运行环境",
	NoEnvironment:  "不使用环境",
	Bail:           "失败即停 (--bail)",
	CookieSession:  "共享 Cookie 会话",
	Save:           "保存套件",
	Delete:         "删除套件",
	Run:            "运行套件",
	Running:        "运行中...",
	CopyCLI:        "复制无头 CLI 命令",
	Copied:         "已复制",
	Steps:          "跨请求组测试步骤",
	AddStep:        "添加步骤",
	PickCollection: "选择请求组",
	PickRequest:    "选择请求",
	RemoveStep:     "移除",
	Results:        "执行结果与断言汇总",
	Assertions:     "断言",
	Passed:         "通过",
	Failed:         "失败",
	Skipped:        "跳过",
	NoSuites:       "暂无功能测试套件，点击上方按钮新建。",
	NoSteps:        "请从下方选择请求组与请求添加测试步骤。",
	NoResults:      "尚未运行此套件。",
}

var functionalEn = Functional{
	Title:          "Functional Tests",
	NewSuite:       "New Test Suite",
	SuiteName:      "Suite Name",
	Description:    "Description",
	Environment:    "Environment",
	NoEnvironment:  "No Environment",
	Bail:           "Stop on Failure (--bail)",
	CookieSession:  "Share Cookie Session",
	Save:           "Save Suite",
	Delete:         "Delete Suite",
	Run:            "Run Suite",
	Running:        "Running...",
	CopyCLI:        "Copy Headless CLI",
	Copied:         "Copied",
	Steps:          "Cross-Request group Steps",
	AddStep:        "Add Step",
	PickCollection: "Select Request group",
	PickRequest:    "Select Request",
	RemoveStep:     "Remove",
	Results:        "Results & Assertions Summary",
	Assertions:     "Assertions",
	Passed:         "Passed",
	Failed:         "Failed",
	Skipped:        "Skipped",
	NoSuites:       "No functional test suites yet. Click New Test Suite to create one.",
	NoSteps:        "Select a request group and request below to add steps.",
	NoResults:      "Suite has not been run yet.",
}
