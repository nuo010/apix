package i18n

// LoadTestPro is the wording of the scenario-based load studio.
type LoadTestPro struct {
	Title, NewScene, NewSceneHint, SceneName, DeleteScene, SceneActions, KeepOneScene                             string
	PresetDaily, PresetSmall, PresetPeak, Presets                                                                 string
	ModeFixed, ModeRamp, ModeStairs, ModeSpike                                                                    string
	ModeDescFixed, ModeDescRamp, ModeDescStairs, ModeDescSpike                                                    string
	PlanFixed, PlanRamp, PlanStairs, PlanSpike                                                                    string
	ThreadMode, CurveTitle, CurveHint                                                                             string
	Users, UsersTarget, Duration, RampStart, RampUp                                                               string
	StairStart, StairStep, StairHold                                                                              string
	SpikeBase, SpikeAt, SpikeLast, Grace, GraceHint                                                               string
	UnitUsers, UnitSeconds, MinUsers, MinSeconds, MinZero, PlanConflict                                           string
	AddAPI, PickTitle, PickCollection, PickHistory, PickCurrent, PickManual                                       string
	PickSelected, PickAdd, PickCancel, PickEmpty                                                                  string
	APISection, APIsHint, APIEmpty, APIUnsendable                                                                 string
	APIExpandedHint, Editing, Collapse, RemoveAPI, MoveUp, MoveDown                                               string
	ReqName, ReqMethod, ReqURL, ReqParams, ReqHeaders, ReqBody, ReqAuth, ReqWait                                  string
	Start, StartHint, Stop, Save, SaveHint, Config, ReportTab                                                     string
	Export, ExportHint, ExportBusy, NoReportHint                                                                  string
	ExportJSON, ExportCSV                                                                                         string
	StatusIdle, StatusRunning, StatusStopped, StatusDone                                                          string
	RunCount, SkipCount, InvalidCount                                                                             string
	SceneNoAPI, SummaryFixed, SummaryTarget                                                                       string
	Progress, Elapsed, ProgressHint                                                                               string
	TabTrend, TabReport, TabResults, TabSummary                                                                   string
	TotalRequests, Success, OnlineNow, PeakUsers, TPS, AvgMs, P95Ms, Failed, ErrorRate                            string
	LegendLatency, LegendTPS                                                                                      string
	RunStatus, StartAt, OnlineUsers, Traffic, ModeLine, TrendEmpty, TrendHint                                     string
	ResultsEmpty, LogEmpty                                                                                        string
	ColAPI, ColCount, ColFail, ColAvg, ColMax, ColTime, ColVU, ColCode, ColNote, ResultsShown                     string
	SummaryTotal, SummarySuccessFail, SummaryDuration, SummaryPeak, SummaryLatency, SummaryThroughput, SummaryLog string
	Saved, Exported, NeedAPI, RunFailed, ConfirmDelete                                                            string
}

var loadTestProZh = LoadTestPro{
	Title: "压测工作台", NewScene: "添加场景", NewSceneHint: "新建一个空白场景", SceneName: "场景名称",
	DeleteScene: "删除场景", SceneActions: "场景操作", KeepOneScene: "至少保留一个场景",
	PresetDaily: "日常巡检", PresetSmall: "小规模并发", PresetPeak: "高峰模拟", Presets: "常用预设",
	ModeFixed: "固定", ModeRamp: "递增", ModeStairs: "阶梯", ModeSpike: "尖刺",
	ModeDescFixed:  "全程保持同一批用户数，适合稳定负载测试。",
	ModeDescRamp:   "用户从起点平滑增加到目标人数，适合找系统拐点。",
	ModeDescStairs: "每隔一段时间固定增加一批用户，逐档观察表现。",
	ModeDescSpike:  "平时少量用户，先快速冲到峰值并保持一会儿再回落，测突发流量。",
	PlanFixed:      "保持 %d 人并发，持续 %d 秒。",
	PlanRamp:       "从 %d 人增至 %d 人，用时 %d 秒，总时长 %d 秒。",
	PlanStairs:     "从 %d 人起，每 %d 秒增加 %d 人，最高 %d 人，总时长 %d 秒。",
	PlanSpike:      "基线 %d 人，%d 秒内冲至 %d 人并保持 %d 秒，之后回落，总时长 %d 秒。",
	ThreadMode:     "负载配置", CurveTitle: "曲线预览", CurveHint: "按真实调度逐秒计算",
	Users: "并发人数", UsersTarget: "目标人数", Duration: "持续时间", RampStart: "起始人数", RampUp: "递增时长",
	StairStart: "起始人数", StairStep: "每次增加", StairHold: "每档持续",
	SpikeBase: "平时人数", SpikeAt: "冲顶用时", SpikeLast: "峰值持续",
	Grace: "完成等待", GraceHint: "到达持续时间后，再等这么久让已发出的请求返回，超时按失败记录。",
	UnitUsers: "人", UnitSeconds: "秒", MinUsers: "人数至少为 1", MinSeconds: "时长至少为 1 秒", MinZero: "不能是负数", PlanConflict: "峰值人数不能低于平时人数",
	AddAPI: "添加接口", PickTitle: "添加接口到场景", PickCollection: "从集合选", PickHistory: "从历史选", PickCurrent: "当前标签", PickManual: "手动新建",
	PickSelected: "已选", PickAdd: "添加", PickCancel: "取消", PickEmpty: "这里还没有可添加的请求",
	APISection: "请求接口", APIsHint: "点接口行展开编辑参数、Header、Body 和认证",
	APIEmpty:        "这个场景还没有接口，启动时会被跳过",
	APIUnsendable:   "未填地址",
	APIExpandedHint: "压测时会按这里的参数、Header、Body 和认证真实发出请求；变量会在发送时解析。",
	Editing:         "正在编辑", Collapse: "收起", RemoveAPI: "移除接口", MoveUp: "上移", MoveDown: "下移",
	ReqName: "请求名称", ReqMethod: "方法", ReqURL: "地址 URL", ReqParams: "Query 参数", ReqHeaders: "请求头 Header", ReqBody: "请求体 Body", ReqAuth: "认证", ReqWait: "等待（毫秒）",
	Start: "开始压测", StartHint: "用当前配置启动一轮压测", Stop: "停止压测", Save: "保存计划", SaveHint: "把所有场景写入本地压测配置",
	Config: "配置", ReportTab: "运行报告",
	Export: "导出", ExportHint: "导出最近一轮报告", ExportBusy: "运行结束后才能导出", NoReportHint: "还没有报告，先运行一轮压测",
	ExportJSON: "导出 JSON", ExportCSV: "导出 CSV",
	StatusIdle: "未开始", StatusRunning: "运行中", StatusStopped: "已停止", StatusDone: "已完成",
	RunCount: "%d 个场景参与", SkipCount: "%d 个场景未配置接口，启动时跳过", InvalidCount: "%d 个场景参数无效",
	SceneNoAPI: "未配置接口", SummaryFixed: "并发 %d 人 · %d 秒 · %d 个接口", SummaryTarget: "目标 %d 人 · %d 秒 · %d 个接口",
	Progress: "进度", Elapsed: "已运行", ProgressHint: "剩余",
	TabTrend: "实时趋势", TabReport: "报表", TabResults: "结果表", TabSummary: "结束报告",
	TotalRequests: "已发出请求", Success: "成功", OnlineNow: "当前在线", PeakUsers: "峰值用户", TPS: "每秒请求", AvgMs: "平均响应", P95Ms: "P95", Failed: "失败", ErrorRate: "错误率",
	LegendLatency: "平均响应", LegendTPS: "每秒请求",
	RunStatus: "运行状态", StartAt: "开始时间", OnlineUsers: "在线用户", Traffic: "网络流量", ModeLine: "线程模式",
	TrendEmpty: "趋势图将在采样后显示", TrendHint: "启动压测后，这里会显示响应时间、每秒请求和错误数",
	ResultsEmpty: "还没有请求记录，发出请求后逐条显示", LogEmpty: "暂无运行日志",
	ColAPI: "接口", ColCount: "次数", ColFail: "失败", ColAvg: "平均", ColMax: "最大", ColTime: "时间", ColVU: "用户", ColCode: "状态", ColNote: "说明", ResultsShown: "仅显示最近",
	SummaryTotal: "总请求", SummarySuccessFail: "成功 / 失败", SummaryDuration: "持续时间", SummaryPeak: "峰值用户", SummaryLatency: "响应时间", SummaryThroughput: "吞吐", SummaryLog: "运行日志",
	Saved: "压测计划已保存", Exported: "压测报告已导出", NeedAPI: "所有场景都没有可用接口，先给至少一个场景添加带地址的接口", RunFailed: "压测失败", ConfirmDelete: "删除后无法恢复，确定删除这个场景？",
}

var loadTestProEn = LoadTestPro{
	Title: "Load Studio", NewScene: "Add scene", NewSceneHint: "Add an empty scene", SceneName: "Scene name",
	DeleteScene: "Delete scene", SceneActions: "Scene actions", KeepOneScene: "Keep at least one scene",
	PresetDaily: "Daily check", PresetSmall: "Small load", PresetPeak: "Peak load", Presets: "Presets",
	ModeFixed: "Fixed", ModeRamp: "Ramp-up", ModeStairs: "Stairs", ModeSpike: "Spike",
	ModeDescFixed:  "Keep the same user count throughout, for a stable load.",
	ModeDescRamp:   "Users ramp smoothly from a start count to the target, to find the breaking point.",
	ModeDescStairs: "Add a fixed batch of users at each interval, to observe level by level.",
	ModeDescSpike:  "Few users normally, then a quick climb to a peak that holds briefly before dropping, to test burst traffic.",
	PlanFixed:      "Hold %d users for %d seconds.",
	PlanRamp:       "Ramp from %d to %d users over %d seconds, total %d seconds.",
	PlanStairs:     "Start at %d users, every %d seconds add %d more up to %d, total %d seconds.",
	PlanSpike:      "Base %d users, over %d seconds ramp to %d users, hold %d seconds, then fall back, total %d seconds.",
	ThreadMode:     "Load configuration", CurveTitle: "Curve preview", CurveHint: "Computed per second from the scheduler",
	Users: "Concurrent users", UsersTarget: "Target users", Duration: "Duration", RampStart: "Start users", RampUp: "Ramp duration",
	StairStart: "Start users", StairStep: "Users per step", StairHold: "Step hold",
	SpikeBase: "Base users", SpikeAt: "Ramp to peak", SpikeLast: "Peak hold",
	Grace: "Grace period", GraceHint: "After the duration ends, wait this long for in-flight requests; slower ones are recorded as failures.",
	UnitUsers: "users", UnitSeconds: "sec", MinUsers: "Needs at least 1 user", MinSeconds: "Needs at least 1 second", MinZero: "Cannot be negative", PlanConflict: "Peak users must be at least the base count",
	AddAPI: "Add API", PickTitle: "Add API to scene", PickCollection: "From collection", PickHistory: "From history", PickCurrent: "Active tab", PickManual: "New request",
	PickSelected: "Selected", PickAdd: "Add", PickCancel: "Cancel", PickEmpty: "No requests available here",
	APISection: "Requests", APIsHint: "Click a row to edit its params, headers, body and auth",
	APIEmpty: "This scene has no APIs yet and is skipped at start", APIUnsendable: "No URL",
	APIExpandedHint: "The run sends the real params, headers, body and auth below; variables are resolved at send time.",
	Editing:         "Editing", Collapse: "Collapse", RemoveAPI: "Remove API", MoveUp: "Move up", MoveDown: "Move down",
	ReqName: "Request name", ReqMethod: "Method", ReqURL: "URL", ReqParams: "Query params", ReqHeaders: "Headers", ReqBody: "Body", ReqAuth: "Auth", ReqWait: "Wait (ms)",
	Start: "Start load test", StartHint: "Run every configured scene once", Stop: "Stop", Save: "Save plan", SaveHint: "Write all scenes to the local load test config",
	Config: "Setup", ReportTab: "Report",
	Export: "Export", ExportHint: "Export the latest report", ExportBusy: "Available after the run ends", NoReportHint: "No report yet, run a load test first",
	ExportJSON: "Export JSON", ExportCSV: "Export CSV",
	StatusIdle: "Not started", StatusRunning: "Running", StatusStopped: "Stopped", StatusDone: "Completed",
	RunCount: "%d scenes run", SkipCount: "%d scenes have no APIs and are skipped", InvalidCount: "%d scenes have invalid parameters",
	SceneNoAPI: "No APIs", SummaryFixed: "%d users · %d sec · %d APIs", SummaryTarget: "target %d users · %d sec · %d APIs",
	Progress: "Progress", Elapsed: "Elapsed", ProgressHint: "Remaining",
	TabTrend: "Trend", TabReport: "Report", TabResults: "Results", TabSummary: "Summary",
	TotalRequests: "Requests", Success: "Success", OnlineNow: "Online now", PeakUsers: "Peak users", TPS: "TPS", AvgMs: "Avg", P95Ms: "P95", Failed: "Failed", ErrorRate: "Error rate",
	LegendLatency: "Avg latency", LegendTPS: "Requests per second",
	RunStatus: "Status", StartAt: "Started at", OnlineUsers: "Online users", Traffic: "Traffic", ModeLine: "Thread mode",
	TrendEmpty: "Trend appears after sampling", TrendHint: "After starting, response time, TPS and errors are plotted here",
	ResultsEmpty: "No request records yet, they appear as requests are sent", LogEmpty: "No run log yet",
	ColAPI: "API", ColCount: "Count", ColFail: "Fail", ColAvg: "Avg", ColMax: "Max", ColTime: "Time", ColVU: "User", ColCode: "Status", ColNote: "Note", ResultsShown: "showing last",
	SummaryTotal: "Total requests", SummarySuccessFail: "Success / failed", SummaryDuration: "Duration", SummaryPeak: "Peak users", SummaryLatency: "Latency", SummaryThroughput: "Throughput", SummaryLog: "Run log",
	Saved: "Load test plan saved", Exported: "Load test report exported", NeedAPI: "No scene has a usable API, add a URL to at least one scene first", RunFailed: "Load test failed", ConfirmDelete: "This cannot be undone. Delete this scene?",
}
