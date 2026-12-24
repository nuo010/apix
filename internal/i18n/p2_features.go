package i18n

// MockServer holds UI copy for the built-in Mock Server manager.
type MockServer struct {
	ConfirmDelete    string
	Title            string
	NewServer        string
	ServerName       string
	Host             string
	Port             string
	APIKey           string
	APIKeyHint       string
	CORS             string
	DefaultDelayMs   string
	GlobalScript     string
	Start            string
	Stop             string
	Running          string
	Stopped          string
	Save             string
	Delete           string
	CopyCLI          string
	Copied           string
	Routes           string
	AddRoute         string
	RouteName        string
	Method           string
	Path             string
	MatchBody        string
	ResponseStatus   string
	ResponseBody     string
	RouteScript      string
	LinkedCols       string
	CallLogs         string
	RefreshLogs      string
	ClearLogs        string
	NoServers        string
	NoLogs           string
	Saved            string
	EmptyTitle       string
	CopyURL          string
	EditServer       string
	Refresh          string
	AddExample       string
	DeleteExample    string
	EditRoute        string
	ExampleCount     string
	Conflict         string
	RequestName      string
	ResponseName     string
	Source           string
	SourceManual     string
	SourceCollection string
	Mode             string
	ModeStatic       string
	ModeScript       string
	TabScript        string
	TabLogs          string
	TabState         string
	LogTime          string
	LogLatency       string
	LogRoute         string
	LogHit           string
	LogError         string
	HitYes           string
	HitNo            string
	StateEmpty       string
	Session          string
	StateKey         string
	StateValue       string
	ClearScript      string
	Examples         string
	BadPort          string
	HeaderLines      string
	DelayMs          string
	DefaultExample   string
	ScriptHint       string
	ScriptAPI        string
	NewRouteName     string
	NewExampleName   string
	NoCollections    string
	ExBody           string
	ExAuth           string
	ExEcho           string
	ExQuery          string
	ExState          string
	ExDelay          string
	ExPath           string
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
	ConfirmDelete  string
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
	ConfirmDelete:    "删除后无法恢复，确定删除这个 Mock 服务配置？",
	Title:            "Mock 服务",
	NewServer:        "新建 Mock 服务",
	ServerName:       "服务名称",
	Host:             "监听地址",
	Port:             "端口",
	APIKey:           "访问密钥 (x-api-key)",
	APIKeyHint:       "留空则不校验密钥",
	CORS:             "启用 CORS",
	DefaultDelayMs:   "默认延迟 (ms)",
	GlobalScript:     "全局 Code Mock 脚本 (JS)",
	Start:            "启动",
	Stop:             "停止",
	Running:          "运行中",
	Stopped:          "已停止",
	Save:             "保存配置",
	Delete:           "删除服务",
	CopyCLI:          "复制无头启动命令",
	Copied:           "已复制",
	Routes:           "路由",
	AddRoute:         "添加路由",
	RouteName:        "路由名称",
	Method:           "方法",
	Path:             "路径 (支持 :param)",
	MatchBody:        "匹配请求体 (可选)",
	ResponseStatus:   "响应状态码",
	ResponseBody:     "响应体",
	RouteScript:      "路由脚本",
	LinkedCols:       "关联文件夹",
	CallLogs:         "调用日志",
	RefreshLogs:      "刷新日志",
	ClearLogs:        "清空日志",
	NoServers:        "新建一台本地 Mock 服务，用静态响应或脚本来应答请求。",
	NoLogs:           "暂无调用记录。",
	Saved:            "Mock 配置已保存",
	EmptyTitle:       "还没有 Mock 服务",
	CopyURL:          "复制基址",
	EditServer:       "编辑服务器",
	Refresh:          "刷新",
	AddExample:       "添加响应示例",
	DeleteExample:    "删除当前示例",
	EditRoute:        "编辑",
	ExampleCount:     "示例",
	Conflict:         "冲突",
	RequestName:      "请求名",
	ResponseName:     "响应示例",
	Source:           "来源",
	SourceManual:     "手工路由",
	SourceCollection: "从文件夹导入",
	Mode:             "模式",
	ModeStatic:       "静态",
	ModeScript:       "脚本",
	TabScript:        "全局脚本",
	TabLogs:          "日志",
	TabState:         "状态",
	LogTime:          "时间",
	LogLatency:       "耗时",
	LogRoute:         "路由名",
	LogHit:           "命中",
	LogError:         "错误",
	HitYes:           "是",
	HitNo:            "否",
	StateEmpty:       "当前会话还没有脚本写入的状态。",
	Session:          "会话",
	StateKey:         "键",
	StateValue:       "值",
	ClearScript:      "清空",
	Examples:         "示例",
	BadPort:          "端口必须是 0 到 65535 的整数",
	HeaderLines:      "响应头",
	DelayMs:          "延迟 (ms)",
	DefaultExample:   "默认示例",
	ScriptHint:       "脚本在每次命中后运行，使用 pm.request、pm.response 和 pm.state。",
	ScriptAPI:        "pm.request.header / query / pathVariable · pm.response.setStatusCode / setHeader / setBody / setDelayMs · pm.state.get / set",
	NewRouteName:     "新路由",
	NewExampleName:   "新示例",
	NoCollections:    "没有可关联的文件夹",
	ExBody:           "按请求体分支",
	ExAuth:           "校验 Bearer",
	ExEcho:           "回显请求",
	ExQuery:          "分页查询",
	ExState:          "轮询计数",
	ExDelay:          "固定延迟",
	ExPath:           "读取路径参数",
}

var mockServerEn = MockServer{
	ConfirmDelete:    "This cannot be undone. Delete this Mock server configuration?",
	Title:            "Mock Server",
	NewServer:        "New Mock Server",
	ServerName:       "Server Name",
	Host:             "Host",
	Port:             "Port",
	APIKey:           "API Key (x-api-key)",
	APIKeyHint:       "Leave empty to disable auth",
	CORS:             "Enable CORS",
	DefaultDelayMs:   "Default Delay (ms)",
	GlobalScript:     "Global Code Mock Script (JS)",
	Start:            "Start",
	Stop:             "Stop",
	Running:          "Running",
	Stopped:          "Stopped",
	Save:             "Save Config",
	Delete:           "Delete Server",
	CopyCLI:          "Copy Headless CLI",
	Copied:           "Copied",
	Routes:           "Routes",
	AddRoute:         "Add Route",
	RouteName:        "Route Name",
	Method:           "Method",
	Path:             "Path (supports :param)",
	MatchBody:        "Match Body (optional)",
	ResponseStatus:   "Status Code",
	ResponseBody:     "Response Body",
	RouteScript:      "Route Script",
	LinkedCols:       "Linked folders",
	CallLogs:         "Call Logs",
	RefreshLogs:      "Refresh Logs",
	ClearLogs:        "Clear Logs",
	NoServers:        "Create a local mock server and answer requests with a static body or a script.",
	NoLogs:           "No calls recorded yet.",
	Saved:            "Mock config saved",
	EmptyTitle:       "No mock servers yet",
	CopyURL:          "Copy base URL",
	EditServer:       "Edit server",
	Refresh:          "Refresh",
	AddExample:       "Add response example",
	DeleteExample:    "Delete example",
	EditRoute:        "Edit",
	ExampleCount:     "Examples",
	Conflict:         "Conflict",
	RequestName:      "Request",
	ResponseName:     "Response example",
	Source:           "Source",
	SourceManual:     "Manual route",
	SourceCollection: "From folder",
	Mode:             "Mode",
	ModeStatic:       "Static",
	ModeScript:       "Script",
	TabScript:        "Global script",
	TabLogs:          "Logs",
	TabState:         "State",
	LogTime:          "Time",
	LogLatency:       "Latency",
	LogRoute:         "Route",
	LogHit:           "Matched",
	LogError:         "Error",
	HitYes:           "Yes",
	HitNo:            "No",
	StateEmpty:       "No script state has been written in this session.",
	Session:          "Session",
	StateKey:         "Key",
	StateValue:       "Value",
	ClearScript:      "Clear",
	Examples:         "Examples",
	BadPort:          "Port must be an integer from 0 to 65535",
	HeaderLines:      "Response headers",
	DelayMs:          "Delay (ms)",
	DefaultExample:   "Default example",
	ScriptHint:       "The script runs after each match using pm.request, pm.response, and pm.state.",
	ScriptAPI:        "pm.request.header / query / pathVariable · pm.response.setStatusCode / setHeader / setBody / setDelayMs · pm.state.get / set",
	NewRouteName:     "New route",
	NewExampleName:   "New example",
	NoCollections:    "No folders to link",
	ExBody:           "Branch on body",
	ExAuth:           "Check Bearer",
	ExEcho:           "Echo request",
	ExQuery:          "Page query",
	ExState:          "Polling counter",
	ExDelay:          "Fixed delay",
	ExPath:           "Read path parameter",
}

var mcpZh = MCP{
	Title:       "MCP 服务 (AI 客户端集成)",
	Description: "通过标准 STDIO JSON-RPC 2.0 接入 Codex、Claude Desktop、Cursor 等本地 AI 客户端，只读发现文件夹/环境（不暴露变量明文）并受控执行请求。",
	CopyConfig:  "复制 MCP 客户端配置",
	Copied:      "已复制 MCP 配置",
	ToolsLabel:  "内置工具：list_workspaces, list_collections, list_environments, list_requests, run_request, run_collection",
	StdioHint:   "命令入口：apix-mcp --data-dir <目录>",
}

var mcpEn = MCP{
	Title:       "MCP Server (AI Client Integration)",
	Description: "Connect Codex, Claude Desktop, or Cursor over standard STDIO JSON-RPC 2.0 to discover folders/environments (without leaking secrets) and run requests.",
	CopyConfig:  "Copy MCP Client Config",
	Copied:      "MCP config copied",
	ToolsLabel:  "Tools: list_workspaces, list_collections, list_environments, list_requests, run_request, run_collection",
	StdioHint:   "Entrypoint: apix-mcp --data-dir <dir>",
}

var functionalZh = Functional{
	ConfirmDelete:  "删除后无法恢复，确定删除这个测试套件？",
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
	Steps:          "跨文件夹测试步骤",
	AddStep:        "添加步骤",
	PickCollection: "选择文件夹",
	PickRequest:    "选择请求",
	RemoveStep:     "移除",
	Results:        "执行结果与断言汇总",
	Assertions:     "断言",
	Passed:         "通过",
	Failed:         "失败",
	Skipped:        "跳过",
	NoSuites:       "暂无功能测试套件，点击上方按钮新建。",
	NoSteps:        "请从下方选择文件夹与请求添加测试步骤。",
	NoResults:      "尚未运行此套件。",
}

var functionalEn = Functional{
	ConfirmDelete:  "This cannot be undone. Delete this test suite?",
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
	Steps:          "Cross-Folder Steps",
	AddStep:        "Add Step",
	PickCollection: "Select Folder",
	PickRequest:    "Select Request",
	RemoveStep:     "Remove",
	Results:        "Results & Assertions Summary",
	Assertions:     "Assertions",
	Passed:         "Passed",
	Failed:         "Failed",
	Skipped:        "Skipped",
	NoSuites:       "No functional test suites yet. Click New Test Suite to create one.",
	NoSteps:        "Select a folder and request below to add steps.",
	NoResults:      "Suite has not been run yet.",
}
