package i18n

// Request holds the strings of the request editor. Owned by that feature's PR.
type Request struct {
	Sending                                                                                                            string
	Preview, PreviewTitle, PreviewClose, PreviewPhase, PreviewLimits                                                   string
	PreviewMaskHelp, PreviewMasked, PreviewURLInvalid                                                                  string
	PreviewVariables, PreviewVariableRow, PreviewNoVariables                                                           string
	PreviewCollection, PreviewEnvironment, PreviewActiveEnvironment, PreviewNoEnvironment                              string
	PreviewWinner, PreviewShadowed, PreviewDisabled                                                                    string
	PreviewUnresolved, PreviewNoUnresolved, PreviewOwn, PreviewFolder                                                  string
	PreviewAuth, PreviewAuthOverride, PreviewAuthQuery, PreviewNoHeaders, PreviewBody                                  string
	Bearer, AuthInherit, AuthMissingContext, AuthParentNone                                                            string
	AuthFromCollection, AuthFromFolder, AuthError, AuthInvalid                                                         string
	CURLFailed, AuthUnsupported                                                                                        string
	AuthDescInherit, AuthDescNone, AuthDescAPIKey, AuthDescBasic, AuthDescBearer, AuthDescDigest                       string
	AuthType, TokenHint, UsernameHint, PasswordHint, APIKeyNameHint, APIKeyValueHint                                   string
	Title, Method, Send, Save, Cancel                                                                                  string
	Params, Headers, Body, Auth, Scripts                                                                               string
	None, Raw, FormData, URLEncoded, Binary                                                                            string
	BodyMode, BodyFormat                                                                                               string
	BodyText, ContentType, Format, InvalidJSON, InvalidXML                                                             string
	Text, File, FilePath, Browse, Enabled                                                                              string
	Basic, APIKey, Digest, Token, Username, Password                                                                   string
	APIKeyName, APIKeyValue, APIKeyLocation, InHeader, InQuery                                                         string
	URL, CopyCURL, DownloadName, DownloadAllFiles, DownloadTruncated                                                   string
	Settings, Timeout, FollowRedirects, VerifyTLS                                                                      string
	ConnectionGroup, SecurityGroup, CaptureGroup, CookiesGroup                                                         string
	CookieSessionEnabled, CookieSessionClear, CookieSessionHistoryError                                                string
	HTTPVersion, HTTPVersionAuto, HTTPVersion11, HTTPVersion2, HTTPVersion2Help                                        string
	Inherit, On, Off, TimeoutHelp                                                                                      string
	CaptureNetlog, CaptureNetlogHelp, CaptureHistory, CaptureHistoryHelp                                               string
	PingInterval, PingIntervalHelp, PingIntervalRange                                                                  string
	ParamName, ParamValue, HeaderName, HeaderValue                                                                     string
	Description, AddParam, AddHeader, BulkEdit, TableEdit                                                              string
	BulkContent, BulkHelp, BulkApply                                                                                   string
	Compact, ContentTypeConflict, ContentTypeUse                                                                       string
	ShowDefaultHeaders, HideDefaultHeaders, DefaultHeaderCount, DefaultHeadersHelp                                     string
	GraphQLQuery, GraphQLVariables, GraphQLRaw, GraphQLEdit                                                            string
	GraphQLSchemaLoad, GraphQLSchemaCancel, GraphQLSchemaLoading, GraphQLSchemaCanceled                                string
	GraphQLSchemaFilter, GraphQLSchemaNoMatches, GraphQLSchemaEmpty                                                    string
	GraphQLSchemaFailed, GraphQLSchemaEndpoint, GraphQLSchemaTooLarge, GraphQLSchemaHTTP                               string
	GraphQLSchemaInvalid, GraphQLSchemaRejected                                                                        string
	Details, HideDetails, QueryParameters                                                                              string
	VarValue, VarRawValue, VarEmptyValue                                                                               string
	VarScopeEnv, VarScopeCollection, VarScopeGlobal, VarScopeDynamic, VarScopeUnresolved                               string
	VarUnresolvedHint, VarUnresolvedNoEnv                                                                              string
	VarDiagnosticUndefined, VarDiagnosticCyclic, VarDiagnosticTooDeep                                                  string
	ResponseDisplayKB, ResponseDownloadMB, ResponseDisplayDescription, ResponseDownloadDescription, ResponseLimitsHelp string
}

var requestZh = Request{
	Sending:           "发送中…",
	ResponseDisplayKB: "响应正文最大显示大小（KiB）", ResponseDownloadMB: "最大响应下载大小（MiB）", ResponseDisplayDescription: "限制正文编辑器显示的大小，完整下载和复制不受此项影响。", ResponseDownloadDescription: "单个请求未覆盖时使用。输入 0 表示不限制。", ResponseLimitsHelp: "留空继承全局设置。下载大小输入 0 表示不限制。",
	ConnectionGroup: "连接", SecurityGroup: "安全", CaptureGroup: "记录与诊断", CookiesGroup: "Cookie 会话",
	CookieSessionEnabled: "使用临时 Cookie 会话", CookieSessionClear: "清空手动 Cookie 会话", CookieSessionHistoryError: "请求失败（未保存错误详情）",
	Details: "接口信息", HideDetails: "隐藏接口信息面板", QueryParameters: "查询参数",
	Preview: "请求预览", PreviewTitle: "发送前只读预览", PreviewClose: "关闭预览",
	PreviewPhase:    "在前置脚本之前计算；按当前请求草稿、已保存的请求组和活动环境实时刷新。",
	PreviewLimits:   "这不是完整的线上报文：不运行脚本、不发送、不保存、不读取上传文件；不计算网络库自动生成的请求头、请求体编码或重定向。WebSocket 不使用此 HTTP 预览。",
	PreviewMaskHelp: "所有变量值均隐藏，包括主机和路径变量；URL 仅显示字面路由结构。查询值、请求头值、凭据、片段及请求体全部隐藏；[masked] 表示已隐藏。未解析的变量及原因列于下方。",
	PreviewMasked:   "值已隐藏", PreviewURLInvalid: "无法预览 URL 或查询参数，请检查 URL（错误详情已隐藏）。",
	PreviewVariables: "变量来源与覆盖", PreviewVariableRow: "%s · %s 第 %d 行 · %s · 值已隐藏", PreviewNoVariables: "没有请求组或环境变量。",
	PreviewCollection: "请求组", PreviewEnvironment: "环境", PreviewActiveEnvironment: "活动环境：%s", PreviewNoEnvironment: "未选择活动环境",
	PreviewWinner: "生效", PreviewShadowed: "被后面的启用行覆盖", PreviewDisabled: "禁用（不参与覆盖）",
	PreviewUnresolved: "未解析的变量", PreviewNoUnresolved: "没有未解析的变量。", PreviewOwn: "当前请求", PreviewFolder: "最近的父文件夹",
	PreviewAuth: "认证：%s · 来源：%s · 凭据已隐藏", PreviewAuthOverride: "显式请求头优先于生成的认证（空值也优先）。",
	PreviewAuthQuery: "查询密钥替换同名查询值；仅用于初始 URL。", PreviewNoHeaders: "没有显式或认证生成的请求头。", PreviewBody: "请求体：%s · 内容和文件路径已隐藏，未读取文件。",
	Bearer: "Bearer", AuthInherit: "继承父级认证", AuthMissingContext: "无法继承认证：所属请求组或请求项已不存在，请重新打开请求或选择独立认证。",
	AuthParentNone: "父级已禁用认证，不会自动添加凭据。", AuthFromCollection: "%s · 来自请求组「%s」", AuthFromFolder: "%s · 来自文件夹「%s」",
	AuthError: "认证错误", AuthInvalid: "认证配置无效，请检查认证类型、密钥位置及请求头名称和值。", CURLFailed: "无法生成 cURL，请检查 URL 查询参数。",
	AuthUnsupported: "不支持的认证类型",
	AuthDescInherit: "使用请求组或文件夹上配置的认证；父级未启用认证时不会添加凭据。",
	AuthDescNone:    "不添加任何认证凭据。",
	AuthType:        "认证类型", TokenHint: "输入令牌（无需添加 \"Bearer \" 前缀）", UsernameHint: "输入用户名", PasswordHint: "输入密码",
	APIKeyNameHint: "例如 X-API-Key", APIKeyValueHint: "输入密钥值",
	AuthDescAPIKey: "发送时将密钥添加到指定请求头或查询参数中。",
	AuthDescBasic:  "使用用户名和密码生成 Base64 编码的 Authorization 请求头。",
	AuthDescBearer: "将令牌作为 Bearer 令牌添加到 Authorization 请求头。",
	AuthDescDigest: "先获取服务器质询（nonce），再计算摘要响应，密码不会明文传输。支持 MD5、MD5-sess、SHA-256 和 SHA-512-256。",
	GraphQLQuery:   "GraphQL 查询", GraphQLVariables: "GraphQL 变量（JSON）", GraphQLRaw: "编辑 JSON", GraphQLEdit: "编辑 GraphQL",
	GraphQLSchemaLoad: "加载模式", GraphQLSchemaCancel: "取消加载模式", GraphQLSchemaLoading: "正在加载 GraphQL 模式…", GraphQLSchemaCanceled: "已取消加载模式。",
	GraphQLSchemaFilter: "筛选根字段", GraphQLSchemaNoMatches: "没有匹配的根字段。", GraphQLSchemaEmpty: "此模式没有可显示的根字段。",
	GraphQLSchemaFailed: "无法加载 GraphQL 模式，请检查端点与网络连接。", GraphQLSchemaEndpoint: "请输入 GraphQL 端点 URL。", GraphQLSchemaTooLarge: "模式响应超过 512 KiB。",
	GraphQLSchemaHTTP: "端点返回了非成功 HTTP 状态。", GraphQLSchemaInvalid: "端点未返回有效的 GraphQL 内省结果。", GraphQLSchemaRejected: "GraphQL 端点返回了内省错误，可能已禁用内省。",
	Title: "请求", Method: "方法", Send: "发送", Save: "保存", Cancel: "取消",
	Params: "参数", Headers: "请求头", Body: "请求体", Auth: "认证", Scripts: "脚本",
	None: "无", Raw: "原始文本", FormData: "表单数据", URLEncoded: "网址编码表单", Binary: "二进制",
	BodyMode: "请求体类型", BodyFormat: "请求体格式",
	BodyText: "请求体内容", ContentType: "内容类型", Format: "格式化", InvalidJSON: "JSON 格式无效", InvalidXML: "XML 格式无效",
	Text: "文本", File: "文件", FilePath: "文件路径", Browse: "浏览", Enabled: "启用",
	Basic: "基本认证", APIKey: "API 密钥", Digest: "Digest 认证", Token: "令牌", Username: "用户名", Password: "密码",
	APIKeyName: "密钥名称", APIKeyValue: "密钥值", APIKeyLocation: "密钥位置", InHeader: "请求头", InQuery: "查询参数",
	URL: "URL", CopyCURL: "复制为 cURL", DownloadName: "响应.bin", DownloadAllFiles: "所有文件", DownloadTruncated: "响应已截断，未保存文件。",
	Settings: "请求设置", Timeout: "超时（毫秒）", FollowRedirects: "跟随重定向", VerifyTLS: "验证 TLS 证书",
	HTTPVersion: "HTTP 版本", HTTPVersionAuto: "自动", HTTPVersion11: "HTTP/1.1", HTTPVersion2: "HTTP/2",
	CaptureNetlog: "记录网络日志", CaptureNetlogHelp: "采集耗时、重定向和连接信息；不影响历史记录。",
	CaptureHistory: "写入历史记录", CaptureHistoryHelp: "保存本次请求及响应快照；与“记录网络日志”独立控制。",
	PingInterval: "WebSocket 心跳间隔（毫秒，0 关闭）", PingIntervalHelp: "客户端主动发送 ping 帧；连续 3 个间隔（至少 2 秒）收不到任何帧即判定断线。", PingIntervalRange: "间隔需为 100–600000 毫秒，0 表示关闭。",
	HTTPVersion2Help: "HTTPS 优先协商 HTTP/2；不支持时使用 HTTP/1.1。",
	Inherit:          "继承", On: "开启", Off: "关闭", TimeoutHelp: "留空以继承全局设置；输入 0 表示永不超时。",
	ParamName: "参数名", ParamValue: "参数值", HeaderName: "请求头名称", HeaderValue: "请求头值",
	Description: "描述", AddParam: "添加参数", AddHeader: "添加请求头", BulkEdit: "批量编辑", TableEdit: "表格编辑",
	BulkContent: "批量参数", BulkHelp: "每行 Key: Value 或 Key=Value；忽略空行、# 和 // 注释。禁用行与描述保留在表格中。", BulkApply: "确定",
	Compact: "压缩 JSON", ContentTypeConflict: "显式 Content-Type: %s 与正文格式不一致；发送仍使用该请求头。", ContentTypeUse: "改为 %s",
	ShowDefaultHeaders: "显示默认请求头", HideDefaultHeaders: "隐藏默认请求头", DefaultHeaderCount: "默认请求头（%d）", DefaultHeadersHelp: "自动添加；同名的已启用自定义请求头优先。",
	VarValue: "当前值", VarRawValue: "原始模板", VarEmptyValue: "（空值）",
	VarScopeEnv: "环境 · %s", VarScopeCollection: "请求组 · %s", VarScopeGlobal: "全局变量",
	VarScopeDynamic: "动态变量", VarScopeUnresolved: "未定义",
	VarUnresolvedHint:      "环境、请求组和全局均未定义此变量。",
	VarUnresolvedNoEnv:     "当前未选择环境，请切换环境或在请求组/全局变量中定义。",
	VarDiagnosticUndefined: "%s · 未定义",
	VarDiagnosticCyclic:    "%s · 循环引用",
	VarDiagnosticTooDeep:   "%s · 超过引用深度上限（%d 层）",
}

var requestEn = Request{
	Sending:           "Sending…",
	ResponseDisplayKB: "Response display limit (KiB)", ResponseDownloadMB: "Response download limit (MiB)", ResponseDisplayDescription: "Limits the body editor without changing downloads or clipboard contents.", ResponseDownloadDescription: "Used when the request has no override. Enter 0 for unlimited downloads.", ResponseLimitsHelp: "Leave fields empty to inherit global settings. Enter 0 for unlimited downloads.",
	ConnectionGroup: "Connection", SecurityGroup: "Security", CaptureGroup: "History and diagnostics", CookiesGroup: "Cookie session",
	CookieSessionEnabled: "Use temporary cookie sessions", CookieSessionClear: "Clear manual cookie sessions", CookieSessionHistoryError: "Request failed (details not saved)",
	Details: "Request details", HideDetails: "Hide request details panel", QueryParameters: "Query parameters",
	Preview: "Request preview", PreviewTitle: "Read-only pre-send preview", PreviewClose: "Close preview",
	PreviewPhase:    "Computed BEFORE pre-request scripts; refreshed from the current draft, stored request group and active environment.",
	PreviewLimits:   "This is not a complete wire request: no scripts, sending, saving or upload file reads. Generated transport headers, body encoding and redirects are not evaluated. WebSocket does not use this HTTP preview.",
	PreviewMaskHelp: "All variable values are hidden, including host and path variables; the URL shows literal routing structure only. Query values, header values, credentials, fragments and body content are hidden; [masked] marks hidden text. Unresolved variables and their reasons appear below.",
	PreviewMasked:   "Values hidden", PreviewURLInvalid: "Cannot preview the URL or query parameters. Check the URL (error details hidden).",
	PreviewVariables: "Variable sources and overrides", PreviewVariableRow: "%s · %s row %d · %s · value hidden", PreviewNoVariables: "No request group or environment variables.",
	PreviewCollection: "Request group", PreviewEnvironment: "Environment", PreviewActiveEnvironment: "Active environment: %s", PreviewNoEnvironment: "No active environment",
	PreviewWinner: "Winner", PreviewShadowed: "Shadowed by a later enabled row", PreviewDisabled: "Disabled (does not override)",
	PreviewUnresolved: "Unresolved variables", PreviewNoUnresolved: "No unresolved variables.", PreviewOwn: "Current request", PreviewFolder: "Nearest parent folder",
	PreviewAuth: "Authentication: %s · Source: %s · credentials hidden", PreviewAuthOverride: "An explicit header takes precedence over generated authentication, including an empty value.",
	PreviewAuthQuery: "The query API key replaces matching query values and applies only to the initial URL.", PreviewNoHeaders: "No explicit or authentication-generated headers.", PreviewBody: "Body: %s · content and file paths hidden; files have not been read.",
	Bearer: "Bearer", AuthInherit: "Inherit", AuthMissingContext: "Cannot inherit authentication: the request group or request item is missing. Reopen the request or select its own authentication.",
	AuthParentNone: "Authentication is disabled by the parent; no credentials will be generated.", AuthFromCollection: "%s · From request group “%s”", AuthFromFolder: "%s · From folder “%s”",
	AuthError: "Authentication error", AuthInvalid: "Invalid authentication configuration. Check the scheme, API key placement, and header name and value.", CURLFailed: "Cannot generate cURL. Check the URL query parameters.",
	AuthUnsupported: "Unsupported authentication",
	AuthDescInherit: "Uses the authentication configured on the parent request group or folder; a parent without authentication adds no credentials.",
	AuthDescNone:    "No authentication credentials are added.",
	AuthType:        "Auth type", TokenHint: "Enter the token (without the \"Bearer \" prefix)", UsernameHint: "Enter the username", PasswordHint: "Enter the password",
	APIKeyNameHint: "e.g. X-API-Key", APIKeyValueHint: "Enter the key value",
	AuthDescAPIKey: "Adds the key to the selected request header or query parameter when the request is sent.",
	AuthDescBasic:  "Builds a Base64-encoded Authorization header from the username and password.",
	AuthDescBearer: "Adds the token to the Authorization header as a bearer token.",
	AuthDescDigest: "Waits for the server's nonce challenge, then answers with a digest response, so the password is never sent in clear text. Supports MD5, MD5-sess, SHA-256, and SHA-512-256.",
	GraphQLQuery:   "GraphQL query", GraphQLVariables: "GraphQL variables (JSON)", GraphQLRaw: "Edit JSON", GraphQLEdit: "Edit GraphQL",
	GraphQLSchemaLoad: "Load schema", GraphQLSchemaCancel: "Cancel schema load", GraphQLSchemaLoading: "Loading GraphQL schema…", GraphQLSchemaCanceled: "Schema load canceled.",
	GraphQLSchemaFilter: "Filter root fields", GraphQLSchemaNoMatches: "No matching root fields.", GraphQLSchemaEmpty: "This schema has no root fields to display.",
	GraphQLSchemaFailed: "Could not load the GraphQL schema. Check the endpoint and connection.", GraphQLSchemaEndpoint: "Enter a GraphQL endpoint URL.", GraphQLSchemaTooLarge: "The schema response exceeds 512 KiB.",
	GraphQLSchemaHTTP: "The endpoint returned an unsuccessful HTTP status.", GraphQLSchemaInvalid: "The endpoint did not return a valid GraphQL introspection result.", GraphQLSchemaRejected: "The endpoint returned GraphQL introspection errors. Introspection may be disabled.",
	Title: "Request", Method: "Method", Send: "Send", Save: "Save", Cancel: "Cancel",
	Params: "Params", Headers: "Headers", Body: "Body", Auth: "Authorization", Scripts: "Scripts",
	None: "None", Raw: "Raw", FormData: "Form data", URLEncoded: "URL encoded", Binary: "Binary",
	BodyMode: "Body type", BodyFormat: "Body format",
	BodyText: "Body content", ContentType: "Content type", Format: "Format", InvalidJSON: "Invalid JSON", InvalidXML: "Invalid XML",
	Text: "Text", File: "File", FilePath: "File path", Browse: "Browse", Enabled: "Enabled",
	Basic: "Basic", APIKey: "API key", Digest: "Digest", Token: "Token", Username: "Username", Password: "Password",
	APIKeyName: "API key name", APIKeyValue: "API key value", APIKeyLocation: "API key location", InHeader: "In header", InQuery: "In query",
	URL: "URL", CopyCURL: "Copy as cURL", DownloadName: "response.bin", DownloadAllFiles: "All files", DownloadTruncated: "Response was truncated. No file was saved.",
	Settings: "Request settings", Timeout: "Timeout (ms)", FollowRedirects: "Follow redirects", VerifyTLS: "Verify TLS",
	HTTPVersion: "HTTP version", HTTPVersionAuto: "Auto", HTTPVersion11: "HTTP/1.1", HTTPVersion2: "HTTP/2",
	CaptureNetlog: "Capture network log", CaptureNetlogHelp: "Collect timings, redirects and connection details; does not affect history.",
	CaptureHistory: "Write to history", CaptureHistoryHelp: "Save this request and a response snapshot; independent of network logging.",
	PingInterval: "WebSocket ping interval (ms, 0 off)", PingIntervalHelp: "Send client-initiated pings; missing every frame for 3 intervals (at least 2s) disconnects the session.", PingIntervalRange: "Interval must be 100-600000 ms, or 0 to turn heartbeats off.",
	HTTPVersion2Help: "Prefer HTTP/2 over HTTPS; use HTTP/1.1 when unavailable.",
	Inherit:          "Inherit", On: "On", Off: "Off", TimeoutHelp: "Leave empty to inherit global settings; enter 0 to disable the timeout.",
	ParamName: "Parameter name", ParamValue: "Parameter value", HeaderName: "Header name", HeaderValue: "Header value",
	Description: "Description", AddParam: "Add parameter", AddHeader: "Add header", BulkEdit: "Bulk edit", TableEdit: "Table edit",
	BulkContent: "Bulk parameters", BulkHelp: "One Key: Value or Key=Value per line; blank lines, # and // comments are ignored. Disabled rows and descriptions stay in the table.", BulkApply: "Apply",
	Compact: "Compact JSON", ContentTypeConflict: "Explicit Content-Type: %s conflicts with the body format; sending still uses this header.", ContentTypeUse: "Use %s",
	ShowDefaultHeaders: "Show default headers", HideDefaultHeaders: "Hide default headers", DefaultHeaderCount: "Default headers (%d)", DefaultHeadersHelp: "Added automatically; enabled custom headers with the same name take precedence.",
	VarValue: "Value", VarRawValue: "Raw template", VarEmptyValue: "(empty)",
	VarScopeEnv: "Env · %s", VarScopeCollection: "Request group · %s", VarScopeGlobal: "Global",
	VarScopeDynamic: "Dynamic", VarScopeUnresolved: "Unresolved",
	VarUnresolvedHint:      "Not defined in the active environment, request group, or global variables.",
	VarUnresolvedNoEnv:     "No active environment selected. Switch environments or define it in request group or global variables.",
	VarDiagnosticUndefined: "%s · Undefined variable",
	VarDiagnosticCyclic:    "%s · Cyclic reference",
	VarDiagnosticTooDeep:   "%s · Expansion depth limit reached (%d levels)",
}
