package i18n

// Settings holds every label and description on the settings page.
type Settings struct {
	Title, Appearance, Requests, History, Data                              string
	General, Integrations                                                   string
	ThemePreview, PreviewTheme                                              string
	Theme, ThemeDescription, Light, Dark, System                            string
	FontSize, FontSizeDescription                                           string
	FontSizeSmall, FontSizeMedium, FontSizeLarge                            string
	JSONIndent, JSONIndentDescription, JSONIndentSpaces                     string
	Language, LanguageDescription, Chinese, English                         string
	ShowRequestInspector, ShowRequestInspectorDescription                   string
	AllowMultipleInstances, AllowMultipleInstancesDescription               string
	ConfirmCloseUnsaved, ConfirmCloseUnsavedDescription                     string
	ShowSystemTrayIcon, ShowSystemTrayIconDescription                       string
	CloseWindow, CloseWindowTray, CloseWindowQuit                           string
	TrayTooltip, TrayShowWindow, TrayHideWindow, TrayQuit                   string
	NavigationRail, NavigationRailDescription                               string
	ShowRailItem, ResetRail, CustomizeRail, Experimental                    string
	RequestSaveHint, RequestDefaults                                        string
	ResponseSaveHint, ResponseUnsaved, ResponseSaved                        string
	ResponseDisplayInvalid, ResponseDownloadInvalid                         string
	SoftwareUpdates                                                         string
	Timeout, TimeoutDescription, NoTimeout                                  string
	FollowRedirects, FollowRedirectsDescription                             string
	VerifyTLS, VerifyTLSDescription, TLSWarning                             string
	HistoryLimit, HistoryDescription                                        string
	DataDirectory, OpenFolder, About, Close                                 string
	BuildInfo, Version, Runtime                                             string
	CopyDiagnostics, DiagnosticsCopied, CopyDiagnosticsError                string
	CheckUpdates, CheckingUpdates, UpdateAvailable, UpdateNoteNumber        string
	CurrentVersion                                                          string
	AutoUpdate, AutoUpdateDescription, AutoUpdateYes, AutoUpdateNo          string
	UpToDate, NoRelease, UpdateFailed                                       string
	DownloadUpdate, InstallUpdate, UpdateConfirm, RestartWarning            string
	InstallingUpdate, InstallFailed, UpdateRestored                         string
	UpdatePlatformUnsupported, UpdateLocationUnsupported                    string
	UpdateProgress, UpdateConnecting                                        string
	UpdateDownloading, UpdatePreparing                                      string
	BackupSync, BackupFile, BackupDescription, Export, Restore              string
	Sync, Server, ServerDescription, WebDAV                                 string
	UploadToServer, RestoreRemote, Configure                                string
	ScheduledUpload, ScheduledUploadDescription, ScheduledPaused            string
	UploadInterval, UploadIntervalDescription, Minutes                      string
	UploadDone                                                              string
	Address, Username, RemoteFile, ServerPassword, BackupPassword           string
	Save, Cancel, Working, BackupDone, RestoreDone                          string
	NotConfigured, ConfirmRestore, RestoreWarning                           string
	BackupPasswordSet, BackupPasswordUnset, BackupPasswordHint              string
	SetBackupPassword, ChangeBackupPassword, NewBackupPassword              string
	SyncError, FileType, FileError, ShortPassword                           string
	S3, GitHub, Gitee, Endpoint, Region, Bucket, ObjectKey                  string
	AccessKey, SecretKey, SnippetID, SnippetFile, APIAddress, PathStyle     string
	ConfigureWebDAV, WebDAVAddress, WebDAVRemotePath, LastSync, NeverSynced string
	TestConnection, TestingConnection, ConnectionOK, ConnectionFailed       string
	ShowPassword, HidePassword                                              string
}

var settingsZh = Settings{
	ThemePreview: "主题预览", PreviewTheme: "预览主题：%s",
	Title: "设置", Appearance: "外观", Requests: "请求", History: "历史记录", Data: "数据",
	General: "通用", Integrations: "集成",
	Theme: "主题", ThemeDescription: "选择应用外观，或跟随系统设置。", Light: "浅色", Dark: "深色", System: "跟随系统",
	FontSize: "字体大小", FontSizeDescription: "选择界面文字大小。", FontSizeSmall: "小", FontSizeMedium: "中", FontSizeLarge: "大",
	JSONIndent: "JSON 缩进", JSONIndentDescription: "设置响应正文格式化时每层的缩进。", JSONIndentSpaces: "%d 个空格",
	Language: "语言", LanguageDescription: "选择界面显示语言。", Chinese: "中文", English: "English",
	ShowRequestInspector: "显示接口信息面板", ShowRequestInspectorDescription: "在宽屏工作台右侧显示接口信息与响应摘要面板。",
	AllowMultipleInstances: "允许多开", AllowMultipleInstancesDescription: "允许同时运行多个 apix 窗口实例；关闭时再次启动将唤起已打开的窗口。",
	ConfirmCloseUnsaved: "关闭未保存标签时提示", ConfirmCloseUnsavedDescription: "关闭有未保存内容的标签前确认；关闭此开关后直接丢弃未保存内容，不自动保存。",
	ShowSystemTrayIcon: "显示系统托盘图标", ShowSystemTrayIconDescription: "关闭后，托盘图标将被隐藏；此时关闭窗口将直接退出应用。",
	CloseWindow: "关闭窗口时", CloseWindowTray: "留在托盘", CloseWindowQuit: "直接退出",
	TrayTooltip: "apix", TrayShowWindow: "显示窗口", TrayHideWindow: "隐藏窗口", TrayQuit: "退出",
	NavigationRail: "左侧导航栏", NavigationRailDescription: "自定义左侧导航栏显示的功能图标。接口与设置始终显示，也可在导航栏右键快捷配置。",
	ShowRailItem: "显示%s", ResetRail: "恢复默认", CustomizeRail: "在设置中管理…", Experimental: "实验性",
	RequestSaveHint: "开关和选项修改后自动保存；代理配置需单独点击保存。", RequestDefaults: "请求默认行为",
	ResponseSaveHint: "修改响应限制后，点击保存生效；留空使用默认值。", ResponseUnsaved: "有未保存的修改", ResponseSaved: "当前配置已保存",
	ResponseDisplayInvalid: "显示大小须为大于 0 的整数，或留空。", ResponseDownloadInvalid: "下载大小须为大于或等于 0 的整数，或留空。",
	SoftwareUpdates: "软件更新",
	Timeout:         "默认超时（秒）", TimeoutDescription: "未单独设置时，请求等待响应的最长时间。", NoTimeout: "不超时",
	FollowRedirects: "跟随重定向", FollowRedirectsDescription: "自动跟随服务器返回的重定向。",
	VerifyTLS: "验证 TLS 证书", VerifyTLSDescription: "验证 HTTPS 服务器的证书。", TLSWarning: "证书验证已关闭，HTTPS 连接可能不安全。",
	HistoryLimit: "历史记录上限", HistoryDescription: "保留的最近请求数量。",
	DataDirectory: "数据目录", OpenFolder: "打开文件夹", About: "关于", Close: "关闭",
	BuildInfo: "构建信息", Version: "版本", Runtime: "运行环境",
	CopyDiagnostics: "复制诊断信息", DiagnosticsCopied: "已复制诊断信息", CopyDiagnosticsError: "复制诊断信息失败",
	CheckUpdates: "检查更新", CheckingUpdates: "正在检查更新…", UpdateAvailable: "发现新版本", UpdateNoteNumber: "%d、",
	CurrentVersion: "当前版本",
	AutoUpdate:     "启动时提示更新", AutoUpdateDescription: "发现新版本时弹出提示，不会自动安装；选择“否”时仅在左侧栏底部显示下载按钮。", AutoUpdateYes: "是", AutoUpdateNo: "否",
	UpToDate: "已是最新版本", NoRelease: "尚无已发布版本", UpdateFailed: "检查更新失败",
	DownloadUpdate: "下载更新", InstallUpdate: "安装并重启", UpdateConfirm: "安装 apix 更新",
	RestartWarning:   "下载并校验后，apix 会关闭、安装更新并重新打开。继续前请保存未保存的修改。",
	InstallingUpdate: "正在下载并校验更新，完成后将重启 apix…", InstallFailed: "安装更新失败",
	UpdateRestored:            "已重新打开更新前的版本，请重试应用内更新。",
	UpdatePlatformUnsupported: "当前系统暂不支持应用内安装更新。",
	UpdateLocationUnsupported: "无法更新当前运行位置。请从可写目录中的正式应用启动；macOS 请运行已移出磁盘映像的 apix.app，Windows 请使用当前用户安装版或便携版。",
	UpdateProgress:            "更新进度", UpdateConnecting: "正在连接下载服务器…", UpdateDownloading: "正在下载更新…", UpdatePreparing: "正在校验并准备重启…",
	BackupSync: "备份与同步", BackupFile: "备份文件", BackupDescription: "加密备份与同步包含文件夹、环境、已保存全局变量、设置、请求历史记录、压测场景配置及全新未保存接口草稿。不包含已有接口的未保存修改、全局变量草稿、Cookie 存储或客户端私钥。",
	Export: "导出", Restore: "恢复", Sync: "同步", Server: "服务器", ServerDescription: "把本机数据加密上传并覆盖远端备份；恢复则用远端数据替换本机数据。",
	WebDAV: "WebDAV", UploadToServer: "上传到服务器", RestoreRemote: "从服务器恢复", Configure: "配置服务器",
	Address: "服务器地址", Username: "用户名",
	RemoteFile: "远端文件", ServerPassword: "服务器密码", BackupPassword: "备份密码", Save: "保存", Cancel: "取消", Working: "正在处理…",
	UploadDone: "已上传到服务器", BackupDone: "备份已导出", RestoreDone: "数据已恢复", NotConfigured: "尚未配置服务器",
	BackupPasswordSet: "已设置", BackupPasswordUnset: "尚未设置",
	BackupPasswordHint: "本地和远端的备份与恢复都使用此密码。恢复旧备份前，请在此设回生成该备份时的密码。",
	SetBackupPassword:  "设置密码", ChangeBackupPassword: "修改密码", NewBackupPassword: "新备份密码",
	ConfirmRestore: "确认从服务器恢复",
	RestoreWarning: "将用服务器上的数据替换本机数据。会先在数据目录保存一份加密安全副本。",
	SyncError:      "同步失败", FileType: "apix 加密备份", FileError: "文件操作失败",
	ShortPassword:   "备份密码至少需要 8 个字符",
	ScheduledUpload: "定时上传", ScheduledUploadDescription: "按设定间隔把本机数据上传到服务器，覆盖远端备份。",
	ScheduledPaused: "定时上传已暂停：请重新配置服务器密钥和备份密码。",
	UploadInterval:  "上传间隔", UploadIntervalDescription: "默认每 60 分钟上传一次。", Minutes: "分钟",

	S3: "S3", GitHub: "GitHub Gist", Gitee: "Gitee", Endpoint: "端点", Region: "区域", Bucket: "存储桶", ObjectKey: "对象路径",
	AccessKey: "访问密钥 ID", SecretKey: "访问密钥", SnippetID: "代码片段 ID", SnippetFile: "代码片段文件", APIAddress: "API 地址", PathStyle: "路径式存储桶",
	ConfigureWebDAV: "配置 WebDAV", WebDAVAddress: "WebDAV 地址", WebDAVRemotePath: "远端文件路径", LastSync: "最近成功同步", NeverSynced: "尚未同步",
	TestConnection: "测试连接", TestingConnection: "正在测试 WebDAV 连接…", ConnectionOK: "WebDAV 连接成功。",
	ConnectionFailed: "WebDAV 连接失败，请检查服务器地址、远端路径、用户名和密码。",
	ShowPassword:     "显示密码", HidePassword: "隐藏密码",
}

var settingsEn = Settings{
	ThemePreview: "Theme preview", PreviewTheme: "Preview theme: %s",
	Title: "Settings", Appearance: "Appearance", Requests: "Requests", History: "History", Data: "Data",
	General: "General", Integrations: "Integrations",
	Theme: "Theme", ThemeDescription: "Choose an appearance or follow your system.", Light: "Light", Dark: "Dark", System: "Follow system",
	FontSize: "Font size", FontSizeDescription: "Choose the interface text size.", FontSizeSmall: "Small", FontSizeMedium: "Medium", FontSizeLarge: "Large",
	JSONIndent: "JSON indentation", JSONIndentDescription: "Set the indentation per level in formatted response bodies.", JSONIndentSpaces: "%d spaces",
	Language: "Language", LanguageDescription: "Choose the interface language.", Chinese: "中文", English: "English",
	ShowRequestInspector: "Show request details panel", ShowRequestInspectorDescription: "Show the request details and response summary panel on the right side of a wide workbench.",
	AllowMultipleInstances: "Allow multiple instances", AllowMultipleInstancesDescription: "Allow running multiple apix windows at the same time; when off, launching again focuses the existing window.",
	ConfirmCloseUnsaved: "Confirm before closing unsaved tabs", ConfirmCloseUnsavedDescription: "Confirm before closing tabs with unsaved content. When off, discard unsaved content directly without saving.",
	ShowSystemTrayIcon: "Show system tray icon", ShowSystemTrayIconDescription: "When off, the tray icon is hidden and closing the window quits the application.",
	CloseWindow: "When closing the window", CloseWindowTray: "Stay in tray", CloseWindowQuit: "Quit",
	TrayTooltip: "apix", TrayShowWindow: "Show window", TrayHideWindow: "Hide window", TrayQuit: "Quit",
	NavigationRail: "Navigation rail", NavigationRailDescription: "Choose which feature icons appear in the left navigation rail. APIs and Settings are always shown; you can also right-click the rail.",
	ShowRailItem: "Show %s", ResetRail: "Reset to defaults", CustomizeRail: "Customize in Settings…", Experimental: "Experimental",
	RequestSaveHint: "Switches and options save automatically. Proxy changes require Save.", RequestDefaults: "Request defaults",
	ResponseSaveHint: "Click Save to apply response limits. Leave blank to use defaults.", ResponseUnsaved: "Unsaved changes", ResponseSaved: "Current configuration saved",
	ResponseDisplayInvalid: "Display size must be an integer greater than 0, or blank.", ResponseDownloadInvalid: "Download size must be an integer of 0 or more, or blank.",
	SoftwareUpdates: "Software updates",
	Timeout:         "Default timeout (seconds)", TimeoutDescription: "Maximum wait for requests without their own timeout.", NoTimeout: "No timeout",
	FollowRedirects: "Follow redirects", FollowRedirectsDescription: "Automatically follow server redirects.",
	VerifyTLS: "Verify TLS certificates", VerifyTLSDescription: "Validate the HTTPS server certificate.", TLSWarning: "Certificate verification is off. HTTPS connections may be unsafe.",
	HistoryLimit: "History limit", HistoryDescription: "Number of recent requests to keep.",
	DataDirectory: "Data directory", OpenFolder: "Open folder", About: "About", Close: "Close",
	BuildInfo: "Build info", Version: "Version", Runtime: "Runtime",
	CopyDiagnostics: "Copy diagnostic info", DiagnosticsCopied: "Diagnostic info copied", CopyDiagnosticsError: "Failed to copy diagnostic info",
	CheckUpdates: "Check for updates", CheckingUpdates: "Checking for updates…", UpdateAvailable: "New version available", UpdateNoteNumber: "%d.",
	CurrentVersion: "Current version",
	AutoUpdate:     "Update prompt on startup", AutoUpdateDescription: "Prompt for new versions without installing automatically. Choose No to only show a download button in the rail.", AutoUpdateYes: "Yes", AutoUpdateNo: "No",
	UpToDate: "You're up to date", NoRelease: "No published release yet", UpdateFailed: "Update check failed",
	DownloadUpdate: "Download update", InstallUpdate: "Install and restart", UpdateConfirm: "Install apix update",
	RestartWarning:   "apix will download and verify the update, then close, install it, and reopen. Save any unsaved work before continuing.",
	InstallingUpdate: "Downloading and verifying the update. apix will restart when ready…", InstallFailed: "Update installation failed",
	UpdateRestored:            "apix reopened the previous version. Retry the in-app update.",
	UpdatePlatformUnsupported: "In-app installation is not yet supported on this platform.",
	UpdateLocationUnsupported: "This running location cannot be updated. Launch the packaged application from a writable directory: on macOS, move apix.app out of the disk image; on Windows, use a per-user or portable installation.",
	UpdateProgress:            "Update progress", UpdateConnecting: "Connecting to download server…", UpdateDownloading: "Downloading update…", UpdatePreparing: "Verifying and preparing to restart…",
	BackupSync: "Backup & sync", BackupFile: "Backup file", BackupDescription: "Encrypted backups and sync include folders, environments, saved global variables, settings, request history, load-test scene configurations and brand-new unsaved request drafts. Unsaved edits to existing requests, global variable drafts, cookie jars and client private keys are excluded.",
	Export: "Export", Restore: "Restore", Sync: "Sync", Server: "Server", ServerDescription: "Upload this computer's data encrypted, overwriting the remote backup; restoring replaces local data with the remote data.",
	WebDAV: "WebDAV", UploadToServer: "Upload to server", RestoreRemote: "Restore from server", Configure: "Configure server",
	Address: "Server address", Username: "Username",
	RemoteFile: "Remote file", ServerPassword: "Server password", BackupPassword: "Backup password", Save: "Save", Cancel: "Cancel", Working: "Working…",
	UploadDone: "Uploaded to the server", BackupDone: "Backup exported", RestoreDone: "Data restored", NotConfigured: "Server not configured",
	BackupPasswordSet: "Set", BackupPasswordUnset: "Not set",
	BackupPasswordHint: "Local and remote backups and restores use this password. To restore an older backup, set its original password here first.",
	SetBackupPassword:  "Set password", ChangeBackupPassword: "Change password", NewBackupPassword: "New backup password",
	ConfirmRestore: "Confirm restore from server",
	RestoreWarning: "The data on the server will replace local data. An encrypted safety copy will be saved in the data directory first.",
	SyncError:      "Sync failed", FileType: "apix encrypted backup", FileError: "File operation failed",
	ShortPassword:   "Backup password needs at least 8 characters",
	ScheduledUpload: "Scheduled upload", ScheduledUploadDescription: "Upload this computer's data to the server at the chosen interval, overwriting the remote backup.",
	ScheduledPaused: "Scheduled upload is paused: re-enter the server secret and backup password.",
	UploadInterval:  "Upload interval", UploadIntervalDescription: "Defaults to every 60 minutes.", Minutes: "min",

	S3: "S3", GitHub: "GitHub Gist", Gitee: "Gitee", Endpoint: "Endpoint", Region: "Region", Bucket: "Bucket", ObjectKey: "Object key",
	AccessKey: "Access key ID", SecretKey: "Secret key", SnippetID: "Snippet ID", SnippetFile: "Snippet file", APIAddress: "API address", PathStyle: "Path-style bucket",
	ConfigureWebDAV: "Configure WebDAV", WebDAVAddress: "WebDAV address", WebDAVRemotePath: "Remote file path", LastSync: "Last successful sync", NeverSynced: "Never synced",
	TestConnection: "Test connection", TestingConnection: "Testing WebDAV connection…", ConnectionOK: "WebDAV connection successful.",
	ConnectionFailed: "WebDAV connection failed. Check the server address, remote path, username and password.",
	ShowPassword:     "Show password", HidePassword: "Hide password",
}
