package i18n

// History holds the strings of the History page.
type History struct {
	Title, Search, SearchPlaceholder, ClearSearch        string
	CaseSensitive, WholeWord, ResizePanes                string
	Open, Delete, Clear, CopyURL, CopyError              string
	Resend, CredentialsOmitted                           string
	ConfirmTitle, ConfirmBody                            string
	ConfirmClear, Cancel                                 string
	Empty, NoMatches, SelectEntry                        string
	Today, Yesterday, Error                              string
	DateFormat, TimeFormat                               string
	Method, Status                                       string
	AllMethods, Other, AllStatuses                       string
	Success, Redirect, ClientError, ServerError          string
	CountFormat                                          string
	Target, BodyStat, ParamsStat, Result                 string
	ParamsFormat                                         string
	TabRequest, TabResponse, TabTimeline, TabEvents      string
	SourceDraft, SourceSent, SourceSentHelp              string
	Headers, Body, NoHeaders, NoBody                     string
	BodyFields, BodyFile, BodyText                       string
	ResponseHeaders, ResponseBody                        string
	NoSnapshot, ResponseTruncated, TimelineFailed        string
	Duration                                             string
	EventSent, EventReceived, EventComplete, EventFailed string
	EventTimeFormat                                      string
}

var historyZh = History{
	Title: "历史", Search: "搜索历史", SearchPlaceholder: "按网址或方法搜索", ClearSearch: "清除搜索",
	CaseSensitive: "区分大小写", WholeWord: "全字匹配", ResizePanes: "调整历史列表宽度",
	Open: "打开请求", Delete: "删除记录", Clear: "清空历史", CopyURL: "复制网址", CopyError: "复制失败",
	Resend: "重新发送", CredentialsOmitted: "历史未保存认证信息，请检查认证设置后再发送。",
	ConfirmTitle: "清空所有历史记录？", ConfirmBody: "所有历史记录都将被删除，此操作无法撤销。",
	ConfirmClear: "确认清空", Cancel: "取消",
	Empty: "暂无历史记录。发送请求后会显示在这里。", NoMatches: "没有匹配的历史记录。", SelectEntry: "选择一条历史记录查看详情",
	Today: "今天", Yesterday: "昨天", Error: "错误",
	DateFormat: "2006-01-02", TimeFormat: "15:04",
	Method: "方法", Status: "状态",
	AllMethods: "全部方法", Other: "其他", AllStatuses: "全部状态",
	Success: "2xx", Redirect: "3xx", ClientError: "4xx", ServerError: "5xx",
	CountFormat: "%d 条",
	Target:      "目标", BodyStat: "请求体", ParamsStat: "参数统计", Result: "结果",
	ParamsFormat: "%d 参数 · %d 请求头",
	TabRequest:   "请求", TabResponse: "响应", TabTimeline: "时间线", TabEvents: "事件",
	SourceDraft: "草稿", SourceSent: "实际发送", SourceSentHelp: "实际发送为展开变量与前置脚本后的内容，凭据已脱敏；打开/重发仍使用草稿。",
	Headers: "请求头", Body: "请求体", NoHeaders: "无请求头", NoBody: "无请求体",
	BodyFields: "%d 个字段", BodyFile: "文件：%s", BodyText: "%s · %d 字节",
	ResponseHeaders: "响应头", ResponseBody: "响应体",
	NoSnapshot: "这条记录发送时未保存响应快照，重新发送后可查看完整响应。", ResponseTruncated: "响应体过大，仅显示开头部分。",
	TimelineFailed: "请求在进入传输阶段前失败，因此没有分阶段时间线。",
	Duration:       "耗时",
	EventSent:      "请求已发送", EventReceived: "收到响应", EventComplete: "请求完成", EventFailed: "请求失败",
	EventTimeFormat: "15:04:05.000",
}

var historyEn = History{
	Title: "History", Search: "Search history", SearchPlaceholder: "Search URL or method", ClearSearch: "Clear search",
	CaseSensitive: "Case sensitive", WholeWord: "Whole word", ResizePanes: "Resize history list",
	Open: "Open request", Delete: "Delete entry", Clear: "Clear history", CopyURL: "Copy URL", CopyError: "Copy failed",
	Resend: "Re-send", CredentialsOmitted: "Credentials were not saved in history. Check authentication before sending.",
	ConfirmTitle: "Clear all history?", ConfirmBody: "All history entries will be deleted. This cannot be undone.",
	ConfirmClear: "Confirm clear", Cancel: "Cancel",
	Empty: "No history yet. Sent requests will appear here.", NoMatches: "No matching history entries.", SelectEntry: "Select a history entry to view its details",
	Today: "Today", Yesterday: "Yesterday", Error: "Error",
	DateFormat: "2006-01-02", TimeFormat: "15:04",
	Method: "Method", Status: "Status",
	AllMethods: "All methods", Other: "Other", AllStatuses: "All statuses",
	Success: "2xx", Redirect: "3xx", ClientError: "4xx", ServerError: "5xx",
	CountFormat: "%d entries",
	Target:      "Target", BodyStat: "Body", ParamsStat: "Parameters", Result: "Result",
	ParamsFormat: "%d params · %d headers",
	TabRequest:   "Request", TabResponse: "Response", TabTimeline: "Timeline", TabEvents: "Events",
	SourceDraft: "Draft", SourceSent: "As sent", SourceSentHelp: "As sent shows variables and pre-scripts applied, credentials redacted; open and resend still use the draft.",
	Headers: "Request headers", Body: "Request body", NoHeaders: "No request headers", NoBody: "No request body",
	BodyFields: "%d fields", BodyFile: "File: %s", BodyText: "%s · %d bytes",
	ResponseHeaders: "Response headers", ResponseBody: "Response body",
	NoSnapshot: "No response snapshot was saved when this entry was sent. Re-send it to capture the full response.", ResponseTruncated: "The response body is large; only its beginning is shown.",
	TimelineFailed: "The request failed before reaching transport, so no phase timeline exists.",
	Duration:       "Duration",
	EventSent:      "Request sent", EventReceived: "Response received", EventComplete: "Request completed", EventFailed: "Request failed",
	EventTimeFormat: "15:04:05.000",
}
