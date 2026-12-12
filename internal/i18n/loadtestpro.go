package i18n

type LoadTestPro struct {
	Title, NewScene, SceneName, DeleteScene                                                                       string
	PresetDaily, PresetSmall, PresetPeak, PresetCustom                                                            string
	ModeFixed, ModeRamp, ModeStairs, ModeSpike                                                                    string
	ModeDescFixed, ModeDescRamp, ModeDescStairs, ModeDescSpike                                                    string
	ThreadMode, CurveTitle, CurveHint                                                                             string
	Users, UsersTarget, Duration, RampStart, RampUp                                                               string
	StairStart, StairStep, StairHold                                                                              string
	SpikeBase, SpikeAt, SpikeLast, Grace, OnError                                                                 string
	ContinueOnError, StopOnError                                                                                  string
	AddAPI, PickTitle, PickCollection, PickHistory, PickCurrent, PickManual                                       string
	PickSelected, PickAdd, PickCancel, PickEmpty                                                                  string
	APIsHint, APIEmpty, APIEmptyAddr, APIDetailHint, APIExpandedHint                                              string
	ReqName, ReqMethod, ReqURL, ReqParams, ReqHeaders, ReqBody, ReqAuth, ReqWait                                  string
	Start, Stop, Save, Config, ExportJSON, ExportCSV                                                              string
	StatusIdle, StatusRunning, StatusStopped, StatusDone                                                          string
	Progress, Elapsed, ProgressHint                                                                               string
	TabTrend, TabReport, TabResults, TabSummary                                                                   string
	TotalRequests, Success, OnlineNow, PeakUsers, TPS, AvgMs, P95Ms, Failed, ErrorRate                            string
	RunStatus, StartAt, OnlineUsers, Traffic, ModeLine, TrendEmpty, TrendHint                                     string
	ColAPI, ColCount, ColFail, ColAvg, ColMax, ColTime, ColVU, ColCode, ColNote, ResultsShown                     string
	SummaryTotal, SummarySuccessFail, SummaryDuration, SummaryPeak, SummaryLatency, SummaryThroughput, SummaryLog string
	Saved, Exported, NeedAPI, RunFailed, ConfirmDelete                                                            string
}

var loadTestProZh = LoadTestPro{
	Title: "压测工作台", NewScene: "添加场景", SceneName: "场景名称", DeleteScene: "删除场景",
	PresetDaily: "日常巡检", PresetSmall: "小规模并发", PresetPeak: "高峰模拟", PresetCustom: "自定义",
	ModeFixed: "固定", ModeRamp: "递增", ModeStairs: "阶梯", ModeSpike: "尖刺",
	ModeDescFixed:  "全程保持同一批用户数，适合稳定负载测试。",
	ModeDescRamp:   "用户从起点平滑增加到目标人数，适合找系统拐点。",
	ModeDescStairs: "每隔一段时间固定增加一批用户，逐档观察表现。",
	ModeDescSpike:  "平时少量用户，某一刻瞬间冲到峰值再回落，测突发流量。",
	ThreadMode:     "线程模式", CurveTitle: "用户数曲线预览", CurveHint: "用户怎么进入系统",
	Users: "同时多少人访问", UsersTarget: "目标人数", Duration: "持续时间", RampStart: "起始人数", RampUp: "递增时长",
	StairStart: "起始人数", StairStep: "每次增加", StairHold: "每档持续",
	SpikeBase: "平时人数", SpikeAt: "尖刺出现在", SpikeLast: "峰值持续", Grace: "完成等待", OnError: "出错后",
	ContinueOnError: "继续测试，记录错误", StopOnError: "立即停止",
	AddAPI: "添加接口", PickTitle: "添加接口到场景", PickCollection: "从集合选", PickHistory: "从历史选", PickCurrent: "当前标签", PickManual: "手动新建",
	PickSelected: "已选", PickAdd: "添加", PickCancel: "取消", PickEmpty: "这里还没有可添加的请求",
	APIsHint: "点接口行可展开查看 / 编辑请求信息", APIEmpty: "这个场景还没有接口，点下面按钮添加",
	APIEmptyAddr: "未填地址，点添加接口从集合选", APIDetailHint: "点接口行可展开查看 / 编辑请求信息", APIExpandedHint: "压测时会按这里的参数、Header、Body 和认证真实发出请求；变量会在发送时解析。",
	ReqName: "请求名称", ReqMethod: "方法", ReqURL: "地址 URL", ReqParams: "Query 参数", ReqHeaders: "请求头 Header", ReqBody: "请求体 Body", ReqAuth: "认证", ReqWait: "等待（毫秒）",
	Start: "开始压测", Stop: "停止压测", Save: "保存计划", Config: "配置", ExportJSON: "导出 JSON", ExportCSV: "导出 CSV",
	StatusIdle: "未开始", StatusRunning: "运行中", StatusStopped: "已停止", StatusDone: "已完成",
	Progress: "进度", Elapsed: "已运行", ProgressHint: "剩余",
	TabTrend: "实时趋势", TabReport: "报表", TabResults: "结果表", TabSummary: "结束报告",
	TotalRequests: "已发出请求", Success: "成功", OnlineNow: "当前在线", PeakUsers: "峰值用户", TPS: "每秒请求", AvgMs: "平均响应", P95Ms: "P95", Failed: "失败", ErrorRate: "错误率",
	RunStatus: "运行状态", StartAt: "开始时间", OnlineUsers: "在线用户", Traffic: "网络流量", ModeLine: "线程模式", TrendEmpty: "趋势图将在采样后显示", TrendHint: "启动压测后，这里会显示响应时间、每秒请求和错误数",
	ColAPI: "接口", ColCount: "次数", ColFail: "失败", ColAvg: "平均", ColMax: "最大", ColTime: "时间", ColVU: "用户", ColCode: "状态", ColNote: "说明", ResultsShown: "仅显示最近",
	SummaryTotal: "总请求", SummarySuccessFail: "成功 / 失败", SummaryDuration: "持续时间", SummaryPeak: "峰值用户", SummaryLatency: "响应时间", SummaryThroughput: "吞吐", SummaryLog: "运行日志",
	Saved: "压测计划已保存", Exported: "压测报告已导出", NeedAPI: "请先添加至少一个带地址的接口", RunFailed: "压测失败", ConfirmDelete: "确定删除这个场景？",
}

var loadTestProEn = LoadTestPro{
	Title: "Load Studio", NewScene: "Add scene", SceneName: "Scene name", DeleteScene: "Delete scene",
	PresetDaily: "Daily check", PresetSmall: "Small load", PresetPeak: "Peak load", PresetCustom: "Custom",
	ModeFixed: "Fixed", ModeRamp: "Ramp-up", ModeStairs: "Stairs", ModeSpike: "Spike",
	ModeDescFixed:  "Keep the same user count throughout, for a stable load.",
	ModeDescRamp:   "Users ramp smoothly from a start count to the target, to find the breaking point.",
	ModeDescStairs: "Add a fixed batch of users at each interval, to observe level by level.",
	ModeDescSpike:  "Few users normally, then a sudden spike and drop, to test burst traffic.",
	ThreadMode:     "Thread mode", CurveTitle: "User curve preview", CurveHint: "How users enter the system",
	Users: "Concurrent users", UsersTarget: "Target users", Duration: "Duration", RampStart: "Start users", RampUp: "Ramp duration",
	StairStart: "Start users", StairStep: "Users per step", StairHold: "Step hold",
	SpikeBase: "Base users", SpikeAt: "Spike at", SpikeLast: "Peak hold", Grace: "Grace period", OnError: "On error",
	ContinueOnError: "Continue and record errors", StopOnError: "Stop immediately",
	AddAPI: "Add API", PickTitle: "Add API to scene", PickCollection: "From collection", PickHistory: "From history", PickCurrent: "Active tab", PickManual: "New request",
	PickSelected: "Selected", PickAdd: "Add", PickCancel: "Cancel", PickEmpty: "No requests available here",
	APIsHint: "Click a row to view / edit request details", APIEmpty: "No APIs in this scene yet, use the button below",
	APIEmptyAddr: "No URL, add an API from a collection", APIDetailHint: "Click a row to view / edit request details", APIExpandedHint: "The load test sends the real params, headers, body and auth below; variables are resolved at send time.",
	ReqName: "Request name", ReqMethod: "Method", ReqURL: "URL", ReqParams: "Query params", ReqHeaders: "Headers", ReqBody: "Body", ReqAuth: "Auth", ReqWait: "Wait (ms)",
	Start: "Start load test", Stop: "Stop", Save: "Save plan", Config: "Config", ExportJSON: "Export JSON", ExportCSV: "Export CSV",
	StatusIdle: "Not started", StatusRunning: "Running", StatusStopped: "Stopped", StatusDone: "Completed",
	Progress: "Progress", Elapsed: "Elapsed", ProgressHint: "Remaining",
	TabTrend: "Trend", TabReport: "Report", TabResults: "Results", TabSummary: "Summary",
	TotalRequests: "Requests", Success: "Success", OnlineNow: "Online now", PeakUsers: "Peak users", TPS: "TPS", AvgMs: "Avg", P95Ms: "P95", Failed: "Failed", ErrorRate: "Error rate",
	RunStatus: "Status", StartAt: "Started at", OnlineUsers: "Online users", Traffic: "Traffic", ModeLine: "Thread mode", TrendEmpty: "Trend appears after sampling", TrendHint: "After starting, response time, TPS and errors are plotted here",
	ColAPI: "API", ColCount: "Count", ColFail: "Fail", ColAvg: "Avg", ColMax: "Max", ColTime: "Time", ColVU: "User", ColCode: "Status", ColNote: "Note", ResultsShown: "showing last",
	SummaryTotal: "Total requests", SummarySuccessFail: "Success / failed", SummaryDuration: "Duration", SummaryPeak: "Peak users", SummaryLatency: "Latency", SummaryThroughput: "Throughput", SummaryLog: "Run log",
	Saved: "Load test plan saved", Exported: "Load test report exported", NeedAPI: "Add at least one API with a URL first", RunFailed: "Load test failed", ConfirmDelete: "Delete this scene?",
}
