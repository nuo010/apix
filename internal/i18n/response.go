package i18n

// Response holds the strings of the response viewer. Owned by that feature's PR.
type Response struct {
	More, OtherStatusCodes                string
	Title                                 string
	EmptyTitle, EmptyHint, EmptySend      string
	Sending                               string
	Canceled                              string
	ErrorTitle                            string
	Success                               string
	Received                              string
	Duration                              string
	Size                                  string
	HeaderSizeEstimate                    string
	BodySize, KeptBody                    string
	RequestHeaderSize, RequestBodySize    string
	GzipBodySize, DecodedBodySize         string
	GzipRate, GzipSaved, GzipAdded        string
	Truncated                             string
	Body                                  string
	Headers                               string
	Tests                                 string
	TestsCount                            string
	ViewMode                              string
	Encoding, EncodingAuto                string
	Pretty                                string
	BodyJSON, BodyXML, BodyHTML, BodyYAML string
	BodyJavaScript, BodyMarkdown          string
	BodyHex, BodyBase64                   string
	ViewImage                             string
	ImageMode                             string
	ImageFit, ImageFill, ImageStretch     string
	ImageTile, ImageOriginal              string
	Example, ExampleEmpty                 string
	ExampleSave, ExampleClear             string
	ExamplePinned, ExampleRemoved         string
	CopyJSONKey, CopyJSONValue            string
	CopyJSONObject, CopyJSONArray         string
	CopyJSONAll                           string
	FoldJSONObject, UnfoldJSONObject      string
	FoldJSONArray, UnfoldJSONArray        string
	SortKeys                              string
	SortKeysLimit                         string
	Raw                                   string
	Copy                                  string
	Download                              string

	LargeDownload, LargeDownloadKnown, LargeDownloadUnknown string
	DownloadConfirm, DownloadChoosing                       string
	DownloadProgress, DownloadComplete, DownloadedBody      string

	CopyError                             string
	CompactJSON, FormatJSON, CompactView  string
	MoreTabs, DisplayLimit, PreparingJSON string
	HeaderName                            string
	HeaderValue                           string
	NoHeaders                             string
	Cookies                               string
	Timeline                              string
	Events                                string
	Preview                               string
	Wrap                                  string
	CodeBody                              string
	CaretPosition                         string
	Search                                string
	SearchHint                            string
	SearchRegex, InvalidSearchRegex       string
	NextMatch                             string
	PreviousMatch                         string
	CloseSearch                           string
	MatchCount                            string
	NoMatches                             string
	NoCookies                             string
	CookieDomain                          string
	CookiePath                            string
	CookieExpires                         string
	CookieHTTPOnly                        string
	CookieSecure                          string
	Yes                                   string
	No                                    string
	SessionCookie                         string
	NoTimeline                            string
	Total                                 string
	PhaseTotal                            string
	ConnHTTP                              string
	ConnLocal                             string
	ConnCipher                            string
	ConnIssuer                            string
	ConnTLS                               string
	ConnRemote                            string
	ConnCert                              string
	ConnExpiry                            string
	ConnOverview                          string
	ConnNone                              string
	PhaseDNS                              string
	PhaseConnect                          string
	PhaseTLS                              string
	PhaseSend                             string
	PhaseWait                             string
	PhaseDownload                         string
	PhaseOther                            string
	PreviewUnavailable                    string
	EmptyPreview                          string
	SSEEvents                             string
	SSESettings                           string
	SSETests                              string
	SSECanceled                           string
	SSEError                              string
	SSEConnected                          string
	SSEDisconnect                         string
	SSEDisconnected                       string
	SSEEnded                              string
	SSETimedOut                           string
	SSEFailed                             string
	SSEReconnect                          string
	SSEOverflow                           string
	SSEEmpty                              string
	SSETypeFilter                         string
	SSESearch                             string
	SSEClear                              string
	SSECount                              string
	SSEDetail                             string
	SSEEventType                          string
	SSEEventID                            string
	Netlog                                ResponseNetlog
}

// ResponseNetlog holds the per-send network log strings.
type ResponseNetlog struct {
	Title, Log, Request, Response                              string
	Prepared, BodyType, QueryCount                             string
	RedirectCookie, TLSTimeout, ProxyLine                      string
	Start, DNSStart, DNSDone, ConnectStart                     string
	TLSStart, TLSDone, CertCheck, GotConn                      string
	Sent, FirstByte, DownloadDone, Done                        string
	DNSAddrs, ConnectVia, TLSDetail                            string
	ConnDetail, Reused, NewConn, Direct                        string
	Enabled, Disabled, NoTimeout, Timeout                      string
	Offset, Elapsed, Empty                                     string
	CopyName, CopyValue, CopyRow, Copied                       string
	PhaseUnavailable, ConnectDone, ProtocolPreference          string
	RequestBody, ResponseBody, NoBody, BinaryBody, BodyLimited string
	HeaderEstimate, ResponseReceived, Redirected, Failed       string
}

var responseZh = Response{
	More: "更多响应操作", OtherStatusCodes: "其他常用状态码",
	SearchRegex: "正则表达式", InvalidSearchRegex: "正则无效",
	SSEEvents: "事件流", SSESettings: "设置", SSETests: "测试结果", SSECanceled: "用户已取消", SSEError: "错误：%s",
	SSEConnected: "已连接 SSE 流", SSEDisconnect: "断开连接", SSEDisconnected: "已断开连接",
	SSEEnded: "流已结束", SSETimedOut: "流已超时", SSEFailed: "读取事件流失败", SSEReconnect: "重新连接",
	SSEOverflow: "部分事件超出查看上限，无法显示。", SSEEmpty: "暂无完整事件。",
	SSETypeFilter: "事件类型", SSESearch: "查找事件…", SSEClear: "清空事件", SSECount: "显示 %d / %d", SSEDetail: "事件详情",
	SSEEventType: "类型：%s", SSEEventID: "ID：%s",
	Title: "响应", EmptyTitle: "暂无响应", EmptyHint: "发送请求后，状态、耗时和正文会显示在这里。", EmptySend: "发送请求",
	Sending: "正在发送请求…", Canceled: "请求已取消", ErrorTitle: "请求失败", Success: "请求成功", Received: "接口响应已返回",
	Duration: "耗时", Size: "大小", Truncated: "响应内容已被截断。",
	Body: "响应", Headers: "响应头", Tests: "测试", TestsCount: "测试 (%d)",
	ViewMode: "正文视图", Encoding: "编码方式", EncodingAuto: "自动", Pretty: "美化", Raw: "Raw", Copy: "复制正文", Download: "下载响应", CopyError: "无法复制正文",
	LargeDownload: "下载大文件", LargeDownloadKnown: "文件大小为 %s，是否下载？确认后选择保存位置，文件将直接写入磁盘，不在正文中预览。",
	LargeDownloadUnknown: "响应已超过 %s，服务器未提供总大小。是否继续下载到文件？",
	DownloadConfirm:      "下载文件", DownloadChoosing: "正在选择保存位置…", DownloadProgress: "正在下载", DownloadComplete: "下载完成",
	DownloadedBody: "文件已保存，未加载到正文编辑器。",
	BodyJSON:       "JSON", BodyXML: "XML", BodyHTML: "HTML", BodyYAML: "YAML",
	BodyJavaScript: "JavaScript", BodyMarkdown: "Markdown", BodyHex: "Hex", BodyBase64: "Base64",
	ViewImage:        "查看图片",
	ImageMode:        "图片展示方式",
	ImageFit:         "适应",
	ImageFill:        "填充",
	ImageStretch:     "拉伸",
	ImageTile:        "平铺",
	ImageOriginal:    "原图",
	Example:          "示例",
	ExampleEmpty:     "还没有示例响应。发送后可把本次结果写入，并和接口一起保存。",
	ExampleSave:      "写入示例",
	ExampleClear:     "取消示例",
	ExamplePinned:    "已写入示例，将和接口一起保存",
	ExampleRemoved:   "已取消示例响应",
	CopyJSONKey:      "复制 key",
	CopyJSONValue:    "复制 value",
	CopyJSONObject:   "复制当前对象",
	CopyJSONArray:    "复制当前数组",
	FoldJSONArray:    "折叠当前数组",
	UnfoldJSONArray:  "展开当前数组",
	CopyJSONAll:      "复制全部",
	FoldJSONObject:   "折叠当前对象",
	UnfoldJSONObject: "展开当前对象",
	CompactJSON:      "压缩 JSON", FormatJSON: "格式化 JSON", CompactView: "压缩",
	SortKeys: "JSON Key 排序", SortKeysLimit: "响应正文超过 500 KiB，无法排序 JSON Key；仅影响美化视图。",
	MoreTabs:      "更多响应标签",
	PreparingJSON: "正在格式化 JSON，暂时显示原文片段…",
	DisplayLimit:  "正文已达到显示上限；复制按钮可复制完整的已接收正文。",
	HeaderName:    "名称", HeaderValue: "值", NoHeaders: "没有响应头。",
	Cookies: "Cookie", Timeline: "时间线", Events: "事件", Preview: "预览", Wrap: "自动换行", CodeBody: "响应正文",
	CaretPosition: "第 %d 行，第 %d 列",
	Search:        "查找正文", SearchHint: "查找…", NextMatch: "下一个匹配", PreviousMatch: "上一个匹配", CloseSearch: "关闭查找", MatchCount: "%d / %d", NoMatches: "没有匹配项",
	NoCookies: "没有响应 Cookie。", CookieDomain: "域名", CookiePath: "路径", CookieExpires: "过期时间", CookieHTTPOnly: "HttpOnly", CookieSecure: "Secure",
	Yes: "是", No: "否", SessionCookie: "会话", NoTimeline: "没有时间线数据。", Total: "总耗时",
	PhaseTotal:         "阶段合计: %s",
	HeaderSizeEstimate: "响应头（估算）", BodySize: "响应正文", KeptBody: "已保留正文",
	RequestHeaderSize: "请求头（估算）", RequestBodySize: "请求正文",
	GzipBodySize: "响应正文（gzip）", DecodedBodySize: "解压后",
	GzipRate: "gzip 压缩率", GzipSaved: "节省", GzipAdded: "增加",
	ConnHTTP: "HTTP版本", ConnLocal: "本地地址", ConnCipher: "加密套件", ConnIssuer: "颁发者CN",
	ConnOverview: "网络信息", ConnTLS: "TLS协议", ConnRemote: "远程地址", ConnCert: "证书CN", ConnExpiry: "有效期至", ConnNone: "无",
	PhaseDNS: "DNS 查询", PhaseConnect: "建立连接", PhaseTLS: "TLS 握手", PhaseSend: "发送请求", PhaseWait: "等待响应", PhaseDownload: "下载响应", PhaseOther: "其他",
	PreviewUnavailable: "此响应无法预览。", EmptyPreview: "HTML 中没有可显示的文本。",
	Netlog: ResponseNetlog{
		Title: "网络日志", Log: "日志", Request: "请求", Response: "响应",
		Prepared: "[请求已准备]", BodyType: "请求体类型：%s", QueryCount: "查询参数：启用 %d / 共 %d",
		RedirectCookie: "跟随重定向：%s · Cookie 管理：%s", TLSTimeout: "TLS 证书校验：%s · 超时：%s",
		ProxyLine: "[代理配置] 客户端代理：%s", Start: "[请求开始]",
		DNSStart: "[DNS 查询开始]", DNSDone: "[DNS 查询完成]",
		ConnectStart: "[连接开始]", TLSStart: "[TLS 握手开始]",
		TLSDone: "[TLS 握手完成]", CertCheck: "证书校验：%s",
		GotConn: "[已获取连接]",
		Sent:    "[请求已发送]", FirstByte: "[首字节到达]", DownloadDone: "[下载完成]", Done: "[请求完成]",
		DNSAddrs: "%s -> [%s]", ConnectVia: "%s via %s", TLSDetail: "TLS 连接：%s / %s",
		ConnDetail: "%s：proxy=%s, protocol=%s, local=%s, remote=%s",
		Reused:     "复用连接", NewConn: "新连接", Direct: "直连",
		Enabled: "启用", Disabled: "禁用", NoTimeout: "不超时", Timeout: "%d 秒",
		Offset: "+%s", Elapsed: "耗时=%s", Empty: "本次发送没有网络日志。",
		CopyName: "复制名称", CopyValue: "复制值", CopyRow: "复制整行", Copied: "已复制到剪贴板",
		PhaseUnavailable: "本次未记录此阶段", ConnectDone: "[连接结束]", ProtocolPreference: "HTTP 协议偏好：%s",
		RequestBody: "发送正文", ResponseBody: "响应正文", NoBody: "无正文", BinaryBody: "二进制正文（%s）", BodyLimited: "正文仅显示已采集的前缀。",
		HeaderEstimate: "请求头根据传输配置整理，未捕获逐项发送记录。", ResponseReceived: "[收到响应]", Redirected: "[重定向]", Failed: "[请求失败]",
	},
}

var responseEn = Response{
	More: "More response actions", OtherStatusCodes: "Other common status codes",
	SearchRegex: "Regular expression", InvalidSearchRegex: "Invalid regex",
	SSEEvents: "Event stream", SSESettings: "Settings", SSETests: "Test results", SSECanceled: "Canceled by user", SSEError: "Error: %s",
	SSEConnected: "Connected to SSE stream", SSEDisconnect: "Disconnect", SSEDisconnected: "Disconnected",
	SSEEnded: "Stream ended", SSETimedOut: "Stream timed out", SSEFailed: "Could not read the event stream", SSEReconnect: "Reconnect",
	SSEOverflow: "Some events exceeded the inspection limits and could not be shown.", SSEEmpty: "No complete events yet.",
	SSETypeFilter: "Event type", SSESearch: "Find events…", SSEClear: "Clear events", SSECount: "Showing %d / %d", SSEDetail: "Event details",
	SSEEventType: "Type: %s", SSEEventID: "ID: %s",
	Title: "Response", EmptyTitle: "No response yet", EmptyHint: "Send a request to see its status, timing, and body here.", EmptySend: "Send request",
	Sending: "Sending request…", Canceled: "Request canceled", ErrorTitle: "Request failed", Success: "Request succeeded", Received: "Response received",
	Duration: "Time", Size: "Size", Truncated: "The response body was truncated.",
	Body: "Response", Headers: "Headers", Tests: "Tests", TestsCount: "Tests (%d)",
	ViewMode: "Body view", Encoding: "Encoding", EncodingAuto: "Auto", Pretty: "Pretty", Raw: "Raw", Copy: "Copy body", Download: "Download response", CopyError: "Could not copy body",
	LargeDownload: "Download large file", LargeDownloadKnown: "This file is %s. Download it? Choose a save location to stream it directly to disk without a body preview.",
	LargeDownloadUnknown: "The response exceeds %s, but the server did not provide its total size. Continue downloading to a file?",
	DownloadConfirm:      "Download file", DownloadChoosing: "Choosing save location…", DownloadProgress: "Downloading", DownloadComplete: "Download complete",
	DownloadedBody: "The file was saved without loading it into the body editor.",
	BodyJSON:       "JSON", BodyXML: "XML", BodyHTML: "HTML", BodyYAML: "YAML",
	BodyJavaScript: "JavaScript", BodyMarkdown: "Markdown", BodyHex: "Hex", BodyBase64: "Base64",
	ViewImage:        "View image",
	ImageMode:        "Image display",
	ImageFit:         "Fit",
	ImageFill:        "Fill",
	ImageStretch:     "Stretch",
	ImageTile:        "Tile",
	ImageOriginal:    "Original",
	Example:          "Example",
	ExampleEmpty:     "No example response yet. After a send, save this result with the request.",
	ExampleSave:      "Save as example",
	ExampleClear:     "Remove example",
	ExamplePinned:    "Saved this response as the example",
	ExampleRemoved:   "Removed the example response",
	CopyJSONKey:      "Copy key",
	CopyJSONValue:    "Copy value",
	CopyJSONObject:   "Copy current object",
	CopyJSONArray:    "Copy current array",
	FoldJSONArray:    "Collapse current array",
	UnfoldJSONArray:  "Expand current array",
	CopyJSONAll:      "Copy all",
	FoldJSONObject:   "Collapse current object",
	UnfoldJSONObject: "Expand current object",
	CompactJSON:      "Compact JSON", FormatJSON: "Format JSON", CompactView: "Compact",
	SortKeys: "Sort JSON keys", SortKeysLimit: "Response bodies over 500 KiB cannot be sorted; sorting only affects Pretty view.",
	MoreTabs:      "More response tabs",
	PreparingJSON: "Formatting JSON… Showing a raw preview.",
	DisplayLimit:  "Body display limit reached; Copy copies the full received body.",
	HeaderName:    "Name", HeaderValue: "Value", NoHeaders: "No response headers.",
	Cookies: "Cookies", Timeline: "Timeline", Events: "Events", Preview: "Preview", Wrap: "Word wrap", CodeBody: "Response body",
	CaretPosition: "Ln %d, Col %d",
	Search:        "Find in body", SearchHint: "Find…", NextMatch: "Next match", PreviousMatch: "Previous match", CloseSearch: "Close find", MatchCount: "%d / %d", NoMatches: "No matches",
	NoCookies: "No response cookies.", CookieDomain: "Domain", CookiePath: "Path", CookieExpires: "Expires", CookieHTTPOnly: "HttpOnly", CookieSecure: "Secure",
	Yes: "Yes", No: "No", SessionCookie: "Session", NoTimeline: "No timeline data.", Total: "Total",
	PhaseTotal:         "Phases total: %s",
	HeaderSizeEstimate: "Headers (estimated)", BodySize: "Response body", KeptBody: "Body retained",
	RequestHeaderSize: "Request headers (estimated)", RequestBodySize: "Request body",
	GzipBodySize: "Response body (gzip)", DecodedBodySize: "Decompressed",
	GzipRate: "Gzip savings rate", GzipSaved: "Saved", GzipAdded: "Added",
	ConnHTTP: "HTTP version", ConnLocal: "Local address", ConnCipher: "Cipher suite", ConnIssuer: "Issuer CN",
	ConnOverview: "Network information", ConnTLS: "TLS protocol", ConnRemote: "Remote address", ConnCert: "Certificate CN", ConnExpiry: "Valid until", ConnNone: "None",
	PhaseDNS: "DNS lookup", PhaseConnect: "Connect", PhaseTLS: "TLS handshake", PhaseSend: "Send request", PhaseWait: "Wait for response", PhaseDownload: "Download", PhaseOther: "Other",
	PreviewUnavailable: "Preview is not available for this response.", EmptyPreview: "This HTML has no visible text.",
	Netlog: ResponseNetlog{
		Title: "Network log", Log: "Log", Request: "Request", Response: "Response",
		Prepared: "[Request prepared]", BodyType: "Body type: %s", QueryCount: "Query params: %d enabled / %d total",
		RedirectCookie: "Follow redirects: %s · Cookie management: %s", TLSTimeout: "TLS verification: %s · Timeout: %s",
		ProxyLine: "[Proxy] Client proxy: %s", Start: "[Request start]",
		DNSStart: "[DNS lookup start]", DNSDone: "[DNS lookup done]",
		ConnectStart: "[Connect start]", TLSStart: "[TLS handshake start]",
		TLSDone: "[TLS handshake done]", CertCheck: "Certificate verification: %s",
		GotConn: "[Got connection]",
		Sent:    "[Request sent]", FirstByte: "[First byte received]", DownloadDone: "[Download complete]", Done: "[Request finished]",
		DNSAddrs: "%s -> [%s]", ConnectVia: "%s via %s", TLSDetail: "TLS: %s / %s",
		ConnDetail: "%s: proxy=%s, protocol=%s, local=%s, remote=%s",
		Reused:     "reused connection", NewConn: "new connection", Direct: "DIRECT",
		Enabled: "enabled", Disabled: "disabled", NoTimeout: "no timeout", Timeout: "%d s",
		Offset: "+%s", Elapsed: "took=%s", Empty: "No network log for this send.",
		CopyName: "Copy name", CopyValue: "Copy value", CopyRow: "Copy row", Copied: "Copied to clipboard",
		PhaseUnavailable: "This phase was not recorded", ConnectDone: "[Connect finished]", ProtocolPreference: "HTTP protocol preference: %s",
		RequestBody: "Sent body", ResponseBody: "Response body", NoBody: "No body", BinaryBody: "Binary body (%s)", BodyLimited: "Only the captured body prefix is shown.",
		HeaderEstimate: "Headers are derived from the transport configuration. Individual writes were not captured.", ResponseReceived: "[Response received]", Redirected: "[Redirect]", Failed: "[Request failed]",
	},
}

var httpStatusDescriptions = map[int][2]string{
	200: {"请求成功，服务器已返回结果。", "The request succeeded."},
	201: {"请求成功，已创建资源。", "The request succeeded and created a resource."},
	202: {"请求已接受，处理尚未完成。", "The request was accepted for processing."},
	204: {"请求成功，响应没有正文。", "The request succeeded with no response body."},
	206: {"服务器返回了请求指定的部分内容。", "The server returned the requested byte range."},
	301: {"资源已永久迁移到新地址。", "The resource moved permanently."},
	302: {"资源临时位于其他地址。", "The resource is temporarily at another address."},
	304: {"资源未修改，可继续使用缓存。", "The resource was not modified. Use the cached copy."},
	307: {"临时重定向，保留原请求方法。", "Temporary redirect. Keep the original request method."},
	308: {"永久重定向，保留原请求方法。", "Permanent redirect. Keep the original request method."},
	400: {"请求格式或参数有误。", "The request is malformed or invalid."},
	401: {"需要有效的身份认证凭据。", "Valid authentication credentials are required."},
	403: {"服务器拒绝访问此资源。", "The server refused access to the resource."},
	404: {"服务器找不到请求的资源。", "The requested resource was not found."},
	405: {"此资源不支持当前请求方法。", "The resource does not allow this request method."},
	408: {"服务器等待接收请求超时。", "The server timed out waiting for the request."},
	409: {"请求与资源当前状态冲突。", "The request conflicts with the resource's current state."},
	413: {"请求内容超过服务器允许的大小。", "The request content exceeds the server's limit."},
	415: {"服务器不支持请求的内容类型。", "The server does not support the request's media type."},
	422: {"请求格式可识别，但内容无法处理。", "The server understood the format but could not process the content."},
	429: {"请求过于频繁，服务器触发了限流。", "The server is rate-limiting requests."},
	500: {"服务器内部错误。", "The server encountered an internal error."},
	502: {"网关收到无效的上游响应。", "The gateway received an invalid upstream response."},
	503: {"服务暂时不可用。", "The service is temporarily unavailable."},
	504: {"网关等待上游响应超时。", "The gateway timed out waiting for an upstream response."},
}

var httpStatusClassDescriptions = [...][2]string{
	{"此状态码没有标准分类说明。", "This status code has no standard class description."},
	{"信息响应，请求仍在处理中。", "Informational response. The request is still being processed."},
	{"成功响应，请求已被接收并处理。", "Successful response. The request was received and processed."},
	{"重定向响应，可能需要访问其他地址或使用缓存。", "Redirection response. Another location or a cached copy may be needed."},
	{"客户端错误，服务器无法按当前请求完成操作。", "Client error. The server could not complete the request as sent."},
	{"服务器错误，服务器未能完成请求。", "Server error. The server could not complete the request."},
}

func HTTPStatusDescription(lang Lang, code int) string {
	language := 0
	if lang == En {
		language = 1
	}
	if description, ok := httpStatusDescriptions[code]; ok {
		return description[language]
	}
	class := code / 100
	if class < 1 || class > 5 {
		class = 0
	}
	return httpStatusClassDescriptions[class][language]
}
