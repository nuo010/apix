package i18n

// Collections holds the strings of the collections sidebar and save dialog. Owned by that feature's PR.
type Collections struct {
	Settings, FolderSettings, SettingsTitle, FolderSettingsTitle                                          string
	General, DiscardReload, Unsaved, SettingsSaved, SettingsSaveFailed                                    string
	SettingsMissing, SettingsHelp, SettingsNavigation, SettingsContent                                    string
	DiscardHelp, SettingsFor, SettingsForTarget, RequestCount, SidebarCount                               string
	APISection, OrganizeSection, ExportSection, NativeJSON, NativeJSONHelp                                string
	GuideSection, GuideIntro, GuideScopeTitle, GuideScope, GuideFolderScope                               string
	GuideVariablesTitle, GuideVariables, GuideHeadersTitle, GuideHeaders, GuideAuthTitle, GuideAuth       string
	GuideEditingTitle, GuideEditing                                                                       string
	RunCollection, RunStart, RunCancel, RunClose, RunSetup                                                string
	RunEnvironment, RunNoEnvironment, RunStopOnFailure, RunUseCookieSession                               string
	RunRunning, RunCancelling, RunMissingCollection, RunMissingEnvironment                                string
	RunPassed, RunFailed, RunCancelled, RunSkipped, RunCounts, RunAssertions                              string
	RunRows, RunOrdinal, RunStatus, RunOutcome, RunAssertionColumn                                        string
	RunNoStatus, RunEmpty                                                                                 string
	ShareExport, ShareFormat, ShareNative, SharePostman, ShareHurl, ShareK6                               string
	SharePrivacy, ShareNativeHelp, SharePostmanHelp, ShareHurlHelp, ShareK6Help                           string
	ShareCounts, ShareRequest, ShareSkipped, ShareNotices, ShareFilePreview, ShareConfirm, ShareSave      string
	ShareEmpty, ShareLimit, ShareInvalid, ShareSaveFailed                                                 string
	ShareVariables, ShareEnvironments, ShareCredentials, ShareDescriptions, ShareURL, ShareQuerySyntax    string
	ShareValues, ShareBodyValues, ShareContentType, ShareFiles, ShareScripts, ShareOptions, ShareProtocol string
	ShareBodyMode, ShareMethod, ShareRowName, ShareDisabled, ShareFolders, ShareAuthOverride              string
	ShareUnsupportedAuth, ShareDuplicateHeader, ShareManagedHeader                                        string

	Authentication, AuthSaved, AuthSaveFailed, AuthTargetMissing string
	Scripts, ScriptsHelp                                         string
	Title, NewCollection, NewFolder, NewRequest                  string
	NewGraphQL, NewWebSocket                                     string
	Empty, Name, Collection, Folder, Root                        string
	SaveRequest, Save, Saved, Cancel                             string
	Rename, Delete, DeleteTitle, DeletePrompt                    string
	Open, Duplicate, CopyName, Create                            string
	Add, Actions, Filter, NoMatches                              string
	WorkspaceDefaultName, WorkspaceFilter                        string
	WorkspaceEmpty, WorkspaceNoMatches                           string
	Variables, Headers, Export, VariablesSaved, Exported         string
}

var collectionsZh = Collections{
	Settings: "文件夹设置", FolderSettings: "文件夹设置", SettingsTitle: "%s · 文件夹设置", FolderSettingsTitle: "%s · 文件夹设置",
	General: "概览", DiscardReload: "放弃", DiscardHelp: "放弃更改并重新加载", Unsaved: "有未保存的更改", SettingsSaved: "设置已保存", SettingsSaveFailed: "无法保存设置，请重试。",
	SettingsFor: "%s 的设置", SettingsForTarget: "%s 的设置（%s）", RequestCount: "共 %d 个请求", SidebarCount: "(%d)",
	APISection: "API", OrganizeSection: "组织", ExportSection: "导出", NativeJSON: "apix JSON 文件", NativeJSONHelp: "导出已保存的请求组，包含变量、共享认证和请求。",
	ShareExport: "导出分享模板", ShareFormat: "模板格式", ShareNative: "apix 分享模板", SharePostman: "Postman Collection v2.1", ShareHurl: "Hurl HTTP 模板", ShareK6: "k6 单流程脚本",
	SharePrivacy:     "使用已保存的请求组。名称和字段键可能含有私密信息，分享前请检查完整预览。",
	ShareNativeHelp:  "可导回 apix。填写生成的变量，URL 应包含协议、主机和路径，查询参数单独填写。",
	SharePostmanHelp: "可导入支持 v2.1 的客户端。填写生成的变量。目标客户端的认证冲突处理、编码及默认设置可能不同。",
	ShareHurlHelp:    "在 Hurl 中提供 APIX_* 变量。URL 应包含协议、主机和路径。请补充响应断言并检查 Hurl 的默认设置。",
	ShareK6Help:      "通过环境变量提供 APIX_* 值。按顺序发送 GET/HEAD，默认一个虚拟用户、一次迭代。请检查 k6 的默认设置。",
	ShareCounts:      "包含 %d / %d 个请求", ShareRequest: "请求 %d：%s", ShareSkipped: "跳过请求 %d：%s", ShareNotices: "省略项与兼容性", ShareFilePreview: "文件预览", ShareConfirm: "我已检查文件和省略项", ShareSave: "保存模板",
	ShareEmpty: "没有可导出的请求。", ShareLimit: "请求组超出分享模板的大小或结构限制。", ShareInvalid: "无法从该请求组结构生成模板。", ShareSaveFailed: "未能保存模板。请检查目标位置后重试。",
	ShareVariables: "省略变量值。", ShareEnvironments: "省略环境值、当前选择和共享环境引用。仅 apix 模板保留专用环境的名称和键。", ShareCredentials: "省略已存的认证凭据；需要时提供生成的变量。", ShareDescriptions: "省略字段备注。",
	ShareURL: "以变量替换完整 URL。路径、主机、用户信息和片段不导出。", ShareQuerySyntax: "省略无等号、格式错误或以分号分隔的 URL 查询项。",
	ShareValues: "使用变量替换非空请求头和查询值。", ShareBodyValues: "省略正文内容，支持的字段或正文以变量代替。", ShareContentType: "省略自定义正文媒体类型。", ShareFiles: "不复制本地文件或路径。", ShareScripts: "不翻译前置脚本、响应测试或捕获规则。", ShareOptions: "省略超时、重定向或 TLS 设置。", ShareProtocol: "此格式仅支持普通 HTTP(S) 请求，排除 WebSocket 和 GraphQL 编辑器请求。",
	ShareBodyMode: "此格式不支持该正文类型。", ShareMethod: "此格式不支持该 HTTP 方法。", ShareRowName: "省略空白、动态或不兼容的字段名及其值。", ShareDisabled: "省略禁用的行。", ShareFolders: "文件夹展开为按深度优先顺序排列的请求。", ShareAuthOverride: "认证与显式字段同名。请检查目标客户端的优先级；文本模板按 apix 的优先级处理。",
	ShareUnsupportedAuth: "无法转换此认证设置。", ShareDuplicateHeader: "k6 此模板无法表示重复请求头。", ShareManagedHeader: "此模板无法安全转换传输层控制的请求头。",
	GuideSection: "文件夹指南", GuideIntro: "在同一文件夹中组织 API，集中维护变量、请求头和认证。下面说明每项配置的作用范围与保存方式。",
	GuideScopeTitle: "请求统计", GuideScope: "左侧统计包含当前文件夹及其所有子文件夹中已保存的请求。HTTP 包含 GraphQL 和 SOAP 请求，gRPC 与 WebSocket 单独计数；空文件夹不计入请求总数。点击加号可在当前文件夹创建请求。",
	GuideFolderScope:    "左侧统计包含当前文件夹及其子文件夹中已保存的请求。",
	GuideVariablesTitle: "变量", GuideVariables: "在“变量”中维护键值。请求可通过 {{变量名}} 引用，启用的环境变量会覆盖同名变量。子文件夹使用所属请求组的变量。",
	GuideHeadersTitle: "请求头", GuideHeaders: "在“请求头”中设置当前文件夹下所有请求共用的请求头。按请求组、外层文件夹、内层文件夹、请求的顺序合并；后设置的值覆盖同名请求头。禁用项不会发送。",
	GuideAuthTitle: "身份认证", GuideAuth: "文件夹可以配置共享认证。设为继承的 HTTP 请求使用最近文件夹的认证；“无认证”会停止继承。WebSocket 使用手动请求头。",
	GuideEditingTitle: "编辑与保存", GuideEditing: "名称、变量、请求头和认证的修改会保留在当前标签页草稿中。切换分区不会丢失草稿；点击“保存”后才对请求生效。“放弃”会重新加载已保存的值。导出使用已保存的数据，可能包含凭据。",
	SettingsMissing: "文件夹已不存在。无法保存，请关闭此标签页。", SettingsHelp: "在此管理文件夹名称、变量、请求头和共享认证。更改仅在保存后生效。", SettingsNavigation: "设置导航", SettingsContent: "配置内容",
	RunCollection: "运行请求组", RunStart: "开始运行", RunCancel: "取消运行", RunClose: "关闭",
	RunSetup:       "按请求组中的顺序逐个运行已保存的请求。未保存的更改不会参与运行。",
	RunEnvironment: "运行环境", RunNoEnvironment: "不使用环境", RunStopOnFailure: "遇到失败时停止", RunUseCookieSession: "在本次运行中使用 Cookie 会话",
	RunRunning: "正在运行请求组…", RunCancelling: "正在取消运行…",
	RunMissingCollection: "此请求组已不存在。", RunMissingEnvironment: "所选环境已不存在，请选择其他环境或不使用环境。",
	RunPassed: "通过", RunFailed: "失败", RunCancelled: "已取消", RunSkipped: "已跳过",
	RunCounts: "请求共 %d 项 · 通过 %d · 失败 %d · 取消 %d · 跳过 %d", RunAssertions: "断言：通过 %d · 失败 %d",
	RunRows: "请求结果（按请求组顺序）", RunOrdinal: "序号", RunStatus: "HTTP 状态", RunOutcome: "结果", RunAssertionColumn: "断言", RunNoStatus: "—", RunEmpty: "请求组中没有已保存的请求。",

	Authentication: "身份认证", AuthSaved: "认证已保存", AuthSaveFailed: "无法保存认证，请重试。", AuthTargetMissing: "请求组或文件夹已不存在，无法保存认证。",
	Scripts: "脚本", ScriptsHelp: "请求组与各级文件夹的前置脚本按由外到内执行，请求自身的脚本最后执行；测试脚本按请求、最近文件夹、请求组的顺序运行。保存后对其中所有请求生效。",
	NewWebSocket: "新建 WebSocket",
	NewGraphQL:   "新建 GraphQL 请求",
	Title:        "请求组", NewCollection: "新建请求组", NewFolder: "新建文件夹", NewRequest: "新建 HTTP 请求",
	Empty: "尚无请求组，创建请求组以保存请求。", Name: "名称", Collection: "请求组", Folder: "文件夹", Root: "根目录",
	SaveRequest: "保存请求", Save: "保存", Saved: "请求已保存", Cancel: "取消",
	Rename: "重命名", Delete: "删除", DeleteTitle: "确认删除", DeletePrompt: "删除“%s”及其所有内容？",
	Open: "打开", Duplicate: "创建副本", CopyName: "%s 副本", Create: "创建",
	Add: "添加接口", Actions: "%s 的操作", Filter: "筛选请求组与请求", NoMatches: "没有匹配的请求",
	WorkspaceDefaultName: "我的请求", WorkspaceFilter: "筛选请求",
	WorkspaceEmpty: "还没有已保存的请求。", WorkspaceNoMatches: "没有匹配的请求。",
	Variables: "变量", Headers: "请求头", Export: "导出请求组",
	VariablesSaved: "请求组变量已保存", Exported: "请求组已导出",
}

var collectionsEn = Collections{
	Settings: "Folder settings", FolderSettings: "Folder settings", SettingsTitle: "%s · Folder settings", FolderSettingsTitle: "%s · Folder settings",
	General: "Overview", DiscardReload: "Discard", DiscardHelp: "Discard changes and reload", Unsaved: "Unsaved changes", SettingsSaved: "Settings saved", SettingsSaveFailed: "Could not save settings. Please try again.",
	SettingsFor: "Settings for %s", SettingsForTarget: "Settings for %s (%s)", RequestCount: "%d requests", SidebarCount: "(%d)",
	APISection: "API", OrganizeSection: "Organize", ExportSection: "Export", NativeJSON: "apix JSON file", NativeJSONHelp: "Export the saved request group, including variables, shared authentication and requests.",
	ShareExport: "Export share template", ShareFormat: "Template format", ShareNative: "apix share template", SharePostman: "Postman Collection v2.1", ShareHurl: "Hurl HTTP template", ShareK6: "k6 single-flow script",
	SharePrivacy:     "Uses the saved request group. Names and keys can contain private information. Review the full file before sharing.",
	ShareNativeHelp:  "Import into apix and fill the generated variables. Provide scheme, host and path in the URL variable. Set query values separately.",
	SharePostmanHelp: "Import into a v2.1-compatible client and fill the generated variables. Auth precedence, encoding and defaults may differ by client.",
	ShareHurlHelp:    "Supply APIX_* variables in Hurl. Provide scheme, host and path for each URL. Add your own assertions and review Hurl defaults.",
	ShareK6Help:      "Supply APIX_* environment variables. Runs GET/HEAD steps in order with one VU and one iteration by default. Review k6 defaults.",
	ShareCounts:      "%d of %d requests included", ShareRequest: "Request %d: %s", ShareSkipped: "Skipped request %d: %s", ShareNotices: "Omissions and compatibility", ShareFilePreview: "File preview", ShareConfirm: "I reviewed the file and omissions", ShareSave: "Save template",
	ShareEmpty: "There are no compatible requests to export.", ShareLimit: "The request group exceeds the template size or structure limits.", ShareInvalid: "This request group structure cannot be exported as a template.", ShareSaveFailed: "Could not save the template. Check the destination and retry.",
	ShareVariables: "Saved variable values are omitted.", ShareEnvironments: "Environment values, the active selection and shared links are omitted. Only apix retains local environment names and keys.", ShareCredentials: "Saved credentials are omitted. Supply the generated variables where needed.", ShareDescriptions: "Field descriptions are omitted.",
	ShareURL: "The URL is replaced with a variable. The original host, path, userinfo and fragment are omitted.", ShareQuerySyntax: "Bare, malformed or semicolon-delimited URL query fields are omitted.",
	ShareValues: "Nonempty header and query values are replaced with variables.", ShareBodyValues: "Body content is omitted. Supported bodies or fields use variables.", ShareContentType: "The custom body media type is omitted.", ShareFiles: "Local files and paths are never copied.", ShareScripts: "Pre-request scripts, tests and captures are omitted.", ShareOptions: "Timeout, redirect or TLS overrides are omitted.", ShareProtocol: "This format supports ordinary HTTP(S) requests and excludes WebSocket and GraphQL editor requests.",
	ShareBodyMode: "This format does not support this body mode.", ShareMethod: "This format does not support this HTTP method.", ShareRowName: "Blank, dynamic or incompatible field names and their values are omitted.", ShareDisabled: "Disabled rows are omitted.", ShareFolders: "Folders are flattened in depth-first request order.", ShareAuthOverride: "Auth and an explicit field use the same name. Check target client precedence. Text templates apply apix precedence.",
	ShareUnsupportedAuth: "This auth configuration could not be converted.", ShareDuplicateHeader: "This k6 template cannot represent repeated headers.", ShareManagedHeader: "This template cannot safely convert a transport-managed header.",
	GuideSection: "Folder guide", GuideIntro: "Organize APIs in one folder and maintain shared variables, headers and authentication. This guide explains each scope and how changes are saved.",
	GuideScopeTitle: "Request counts", GuideScope: "The API counts include saved requests in this folder and all its descendants. HTTP includes GraphQL and SOAP requests; gRPC and WebSocket are counted separately. Empty folders do not count as requests. Use the plus buttons to create requests here.",
	GuideFolderScope:    "The API counts include saved requests in this folder and its descendants only.",
	GuideVariablesTitle: "Variables", GuideVariables: "Maintain key/value pairs in Variables. Requests can reference them with {{name}}; enabled environment variables override values with the same name. Child folders use their request group's variables.",
	GuideHeadersTitle: "Headers", GuideHeaders: "Headers apply to every request below this folder. They are merged from the request group through outer and inner folders to the request; later values replace the same header name. Disabled rows are not sent.",
	GuideAuthTitle: "Authentication", GuideAuth: "Folders can configure shared authentication. HTTP requests set to inherit use the nearest folder's configuration; None stops inheritance. WebSocket uses manual headers.",
	GuideEditingTitle: "Editing and saving", GuideEditing: "Name, variable, header and authentication edits stay in this tab's draft when you switch sections. Save applies them to requests; Discard reloads saved values. Export uses saved data and can include credentials.",
	SettingsMissing: "This folder no longer exists. Close this tab; its changes cannot be saved.", SettingsHelp: "Manage the folder name, variables, headers and shared authentication here. Changes take effect only when saved.", SettingsNavigation: "Settings navigation", SettingsContent: "Configuration content",
	RunCollection: "Run request group", RunStart: "Start run", RunCancel: "Cancel run", RunClose: "Close",
	RunSetup:       "Run the saved requests one at a time in request group order. Unsaved changes are excluded.",
	RunEnvironment: "Run environment", RunNoEnvironment: "No environment", RunStopOnFailure: "Stop on failure", RunUseCookieSession: "Use cookie session for this run",
	RunRunning: "Running request group…", RunCancelling: "Cancelling run…",
	RunMissingCollection: "This request group is no longer available.", RunMissingEnvironment: "The selected environment is no longer available. Choose another or select No environment.",
	RunPassed: "Passed", RunFailed: "Failed", RunCancelled: "Cancelled", RunSkipped: "Skipped",
	RunCounts: "%d requests · %d passed · %d failed · %d cancelled · %d skipped", RunAssertions: "Assertions: %d passed · %d failed",
	RunRows: "Request results in request group order", RunOrdinal: "Ordinal", RunStatus: "HTTP status", RunOutcome: "Outcome", RunAssertionColumn: "Assertions", RunNoStatus: "—", RunEmpty: "The request group has no saved requests.",

	Authentication: "Authentication", AuthSaved: "Authentication saved", AuthSaveFailed: "Could not save authentication. Please try again.", AuthTargetMissing: "The request group or folder no longer exists. Authentication could not be saved.",
	Scripts: "Scripts", ScriptsHelp: "Pre-request scripts run outermost first and the request's own script last. Test scripts run for the request, then the nearest folder, then the request group. Saved scripts apply to every request inside.",
	NewWebSocket: "New WebSocket",
	NewGraphQL:   "New GraphQL request",
	Title:        "Request groups", NewCollection: "New request group", NewFolder: "New folder", NewRequest: "New HTTP request",
	Empty: "No request groups yet. Create one to save requests.", Name: "Name", Collection: "Request group", Folder: "Folder", Root: "Root folder",
	SaveRequest: "Save request", Save: "Save", Saved: "Request saved", Cancel: "Cancel",
	Rename: "Rename", Delete: "Delete", DeleteTitle: "Confirm deletion", DeletePrompt: "Delete “%s” and all its contents?",
	Open: "Open", Duplicate: "Duplicate", CopyName: "%s copy", Create: "Create",
	Add: "Add API", Actions: "Actions for %s", Filter: "Filter request groups and requests", NoMatches: "No matching requests",
	WorkspaceDefaultName: "My requests", WorkspaceFilter: "Filter requests",
	WorkspaceEmpty: "No saved requests yet.", WorkspaceNoMatches: "No matching requests.",
	Variables: "Variables", Headers: "Headers", Export: "Export request group",
	VariablesSaved: "Request group variables saved", Exported: "Request group exported",
}
