package i18n

// WebSocket holds all labels of a WebSocket session.
type WebSocket struct {
	URL, Headers, Message, Messages, Connect, Disconnect, Send, Save string
	Connected, Disconnected, Connecting, Sent, Received, Binary      string
	Empty, URLHint, Error, Clear, Truncated                          string
	Hex, HexHint, HexError                                           string
	PingNotApplied, PingApplied, PingTimeout                         string
	ClearAfterSend, SendInterval, StartRepeat, StopRepeat            string
	SendIntervalError, ScriptsHelp, MessageDetail, Copy, Close       string
	NoHandshake, All, BinaryFilter, Filter, Search, NoMatches        string
	Type, Time, Interval, Size, Content, MessageCount                string
	HandshakeRequest, HandshakeResponse, RemoteClosed                string
	StatusConnected, StatusCanceled, StatusDisconnected              string
	ConnectingHint, ConnectFailed                                    string
	ErrURL, ErrCanceled, ErrTimeout, ErrDNS, ErrRefused              string
	ErrTLS, ErrReset, ErrProxy, ErrNetwork, ErrReservedHeader        string
	ErrGeneric, HandshakeRejected, HandshakeInvalid                  string
}

var websocketZh = WebSocket{
	URL: "WebSocket 地址", Headers: "请求头", Message: "消息", Messages: "消息记录",
	Connect: "连接", Disconnect: "断开连接", Send: "发送", Save: "保存",
	Connected: "已连接", Disconnected: "未连接", Connecting: "连接中",
	Sent: "已发送", Received: "已接收", Binary: "二进制消息（Hex 十六进制）",
	Empty: "暂无消息", URLHint: "ws:// 或 wss://", Error: "连接错误", Clear: "清空消息", Truncated: "…（已截断）",
	Hex: "十六进制", HexHint: "按十六进制发送二进制帧",
	HexError:       "消息输入错误：请输入成对的十六进制数字（0–9、a–f、A–F，可含空白）；消息未发送。",
	PingNotApplied: "心跳间隔未应用：请输入 100–600000 毫秒，留空或 0 关闭；修正后才能连接或保存。",
	PingApplied:    "已应用心跳间隔：%d 毫秒（0 为关闭）",
	PingTimeout:    "WebSocket 心跳超时：未收到服务器帧",
	ClearAfterSend: "发送成功后清空", SendInterval: "发送间隔 (ms)", StartRepeat: "开始定时发送", StopRepeat: "停止定时发送",
	SendIntervalError: "发送间隔须为 100–600000 毫秒。",
	ScriptsHelp:       "前置脚本在连接前执行，后置脚本验证 HTTP 握手响应；不会对每条消息执行。",
	MessageDetail:     "消息详情", Copy: "复制消息", Close: "关闭", NoHandshake: "暂无握手信息。",
	All: "全部", BinaryFilter: "二进制", Filter: "消息类型", Search: "查找消息…", NoMatches: "没有匹配的消息",
	Type: "类型", Time: "时间", Interval: "间隔", Size: "大小", Content: "内容",
	MessageCount:     "显示 %d / %d · 发送 %d · 接收 %d",
	HandshakeRequest: "握手请求头", HandshakeResponse: "握手响应头", RemoteClosed: "服务器已断开连接",
	StatusConnected: "WebSocket 已连接", StatusCanceled: "用户已取消", StatusDisconnected: "已断开连接",
	ConnectingHint: "正在连接…", ConnectFailed: "连接失败",
	ErrURL: "WebSocket 地址无效，请使用 ws:// 或 wss:// 开头的完整地址。", ErrCanceled: "连接已取消。",
	ErrTimeout: "连接超时，服务器未在限定时间内响应。", ErrDNS: "无法解析服务器域名，请检查地址和网络。",
	ErrRefused: "服务器拒绝连接，请确认地址端口正确且服务已启动。", ErrTLS: "TLS 安全连接失败，请检查服务器证书。",
	ErrReset: "连接被服务器或网络中断。", ErrProxy: "无法通过代理建立连接，请检查代理设置。",
	ErrNetwork: "网络不可达，请检查本机网络连接。", ErrReservedHeader: "请求头不能包含 WebSocket 握手专用头。",
	HandshakeRejected: "WebSocket 握手失败（HTTP %d）：%s",
	HandshakeInvalid:  "WebSocket 握手失败：服务器返回了 HTTP 101，但握手响应头无效。",
	ErrGeneric:        "连接失败：",
}

var websocketEn = WebSocket{
	URL: "WebSocket URL", Headers: "Headers", Message: "Message", Messages: "Messages",
	Connect: "Connect", Disconnect: "Disconnect", Send: "Send", Save: "Save",
	Connected: "Connected", Disconnected: "Disconnected", Connecting: "Connecting",
	Sent: "Sent", Received: "Received", Binary: "Binary message (Hex)",
	Empty: "No messages yet", URLHint: "ws:// or wss://", Error: "Connection error", Clear: "Clear messages", Truncated: "... (truncated)",
	Hex: "Hex", HexHint: "Send a binary frame from hex digits",
	HexError:       "Message input error: enter pairs of hex digits (0–9, a–f, A–F; whitespace allowed). Message not sent.",
	PingNotApplied: "Heartbeat interval not applied: enter 100–600000 ms, or leave blank / use 0 to disable. Correct it before connecting or saving.",
	PingApplied:    "Applied heartbeat interval: %d ms (0 = off)",
	PingTimeout:    "WebSocket heartbeat timeout: no frames from the server",
	ClearAfterSend: "Clear after successful send", SendInterval: "Interval (ms)", StartRepeat: "Start timed sending", StopRepeat: "Stop timed sending",
	SendIntervalError: "Send interval must be 100–600000 ms.",
	ScriptsHelp:       "Pre-request scripts run before connecting; test scripts validate the HTTP handshake, not individual messages.",
	MessageDetail:     "Message details", Copy: "Copy message", Close: "Close", NoHandshake: "No handshake information yet.",
	All: "All", BinaryFilter: "Binary", Filter: "Message type", Search: "Find messages…", NoMatches: "No matching messages",
	Type: "Type", Time: "Time", Interval: "Interval", Size: "Size", Content: "Content",
	MessageCount:     "Showing %d / %d · Sent %d · Received %d",
	HandshakeRequest: "Handshake request headers", HandshakeResponse: "Handshake response headers", RemoteClosed: "Server closed the connection",
	StatusConnected: "WebSocket connected", StatusCanceled: "Canceled by user", StatusDisconnected: "Disconnected",
	ConnectingHint: "Connecting…", ConnectFailed: "Connection failed",
	ErrURL: "Invalid WebSocket URL. Use a full address starting with ws:// or wss://.", ErrCanceled: "Connection canceled.",
	ErrTimeout: "Connection timed out while waiting for the server.", ErrDNS: "Could not resolve the server name. Check the address and network.",
	ErrRefused: "The server refused the connection. Check the port and whether the service is running.", ErrTLS: "Could not establish a TLS connection. Check the server certificate and TLS configuration.",
	ErrReset: "The connection was interrupted by the server or network.", ErrProxy: "Could not connect through the proxy. Check the proxy settings.",
	ErrNetwork: "Network unreachable. Check your network connection.", ErrReservedHeader: "Request headers must not include reserved WebSocket handshake headers.",
	HandshakeRejected: "WebSocket handshake failed (HTTP %d): %s",
	HandshakeInvalid:  "WebSocket handshake failed: the server returned HTTP 101 with invalid handshake headers.",
	ErrGeneric:        "Connection failed: ",
}
