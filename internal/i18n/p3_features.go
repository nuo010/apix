package i18n

// P3Features holds labels for load tests and editor enhancements.
type P3Features struct {
	// Load Test
	LoadTestTitle       string
	LoadTestNewPlan     string
	LoadTestSavePlan    string
	LoadTestRun         string
	LoadTestStop        string
	LoadTestRunning     string
	LoadTestStopping    string
	LoadTestStopped     string
	LoadTestCompleted   string
	LoadTestFailed      string
	LoadTestByDuration  string
	LoadTestByIteration string
	LoadTestIterations  string
	LoadTestBadNumber   string
	LoadTestBadSpike    string
	LoadTestBadMode     string
	LoadTestBadTarget   string
	LoadTestBadWorker   string
	LoadTestExportJSON  string
	LoadTestExportCSV   string
	LoadTestMode        string
	LoadTestModeFixed   string
	LoadTestModeRampUp  string
	LoadTestModeStairs  string
	LoadTestModeSpike   string
	LoadTestPlanName    string
	LoadTestConcurrency string
	LoadTestDurationMs  string
	LoadTestRampUpMs    string
	LoadTestStairSteps  string
	LoadTestStairHoldMs string
	LoadTestSpikeBase   string
	LoadTestSpikePeak   string
	LoadTestSpikeAtMs   string
	LoadTestSpikeDurMs  string
	LoadTestSteps       string
	LoadTestAddStep     string
	LoadTestImportTab   string
	LoadTestStepURL     string
	LoadTestThinkMs     string
	LoadTestExtractors  string
	LoadTestWorkers     string
	LoadTestWorkersHint string
	LoadTestTotalReqs   string
	LoadTestTPS         string
	LoadTestErrorRate   string
	LoadTestAvgMs       string
	LoadTestP50         string
	LoadTestP90         string
	LoadTestP95         string
	LoadTestP99         string
	LoadTestMaxMs       string
	LoadTestTrend       string
	LoadTestResultTree  string
	LoadTestNoResults   string
	LoadTestSaved       string
	LoadTestExported    string

	// Editor Enhancements
	EditorFind          string
	EditorFindHint      string
	EditorReplace       string
	EditorReplaceOne    string
	EditorReplaceAll    string
	EditorCase          string
	EditorFoldAll       string
	EditorUnfoldAll     string
	EditorFoldLine      string
	EditorUnfoldLine    string
	EditorMatches       string
	EditorWord          string
	EditorWrap          string
	EditorPrevMatch     string
	EditorNextMatch     string
	EditorCloseFind     string
	EditorReplaceToggle string
	EditorMatchCount    string
	EditorDropFiles     string
	EditorDropHint      string
	EditorFileAttached  string
}

var p3Zh = P3Features{
	LoadTestTitle:       "性能压测",
	LoadTestNewPlan:     "新建计划",
	LoadTestSavePlan:    "保存计划",
	LoadTestRun:         "开始压测",
	LoadTestStop:        "停止压测",
	LoadTestRunning:     "压测运行中…",
	LoadTestStopping:    "正在停止压测…",
	LoadTestStopped:     "压测已停止 · 本轮部分结果",
	LoadTestCompleted:   "压测已完成",
	LoadTestFailed:      "压测执行失败",
	LoadTestByDuration:  "按时长",
	LoadTestByIteration: "按迭代次数",
	LoadTestIterations:  "每个虚拟用户的迭代次数",
	LoadTestBadNumber:   "「%s」请输入不小于 %d 且在支持范围内的整数。",
	LoadTestBadSpike:    "峰值并发不能小于基线并发。",
	LoadTestBadMode:     "请选择有效的负载模式。",
	LoadTestBadTarget:   "请为第 %d 个步骤填写有效的 HTTP 或 HTTPS 地址。",
	LoadTestBadWorker:   "第 %d 个 Worker 地址无效，请填写 HTTP 或 HTTPS 基础地址。",
	LoadTestExportJSON:  "导出 JSON",
	LoadTestExportCSV:   "导出 CSV",
	LoadTestMode:        "负载模式",
	LoadTestModeFixed:   "固定并发",
	LoadTestModeRampUp:  "递增式",
	LoadTestModeStairs:  "阶梯式",
	LoadTestModeSpike:   "尖刺式",
	LoadTestPlanName:    "计划名称",
	LoadTestConcurrency: "并发线程数",
	LoadTestDurationMs:  "持续时长 (ms)",
	LoadTestRampUpMs:    "递增时长 (ms)",
	LoadTestStairSteps:  "阶梯数",
	LoadTestStairHoldMs: "每阶梯时长 (ms)",
	LoadTestSpikeBase:   "基线并发",
	LoadTestSpikePeak:   "峰值并发",
	LoadTestSpikeAtMs:   "尖刺开始 (ms)",
	LoadTestSpikeDurMs:  "尖刺持续 (ms)",
	LoadTestSteps:       "压测步骤",
	LoadTestAddStep:     "添加步骤",
	LoadTestImportTab:   "导入当前请求",
	LoadTestStepURL:     "目标 URL",
	LoadTestThinkMs:     "思考时间 (ms)",
	LoadTestExtractors:  "提取器",
	LoadTestWorkers:     "分布式 Worker 节点",
	LoadTestWorkersHint: "可选，逗号分隔的 Worker URL（如 http://127.0.0.1:9091）",
	LoadTestTotalReqs:   "总请求数",
	LoadTestTPS:         "TPS",
	LoadTestErrorRate:   "错误率",
	LoadTestAvgMs:       "平均耗时",
	LoadTestP50:         "P50",
	LoadTestP90:         "P90",
	LoadTestP95:         "P95",
	LoadTestP99:         "P99",
	LoadTestMaxMs:       "最大耗时",
	LoadTestTrend:       "实时趋势（按秒请求量）",
	LoadTestResultTree:  "结果树（最近 200 条）",
	LoadTestNoResults:   "点击「开始压测」以查看实时指标与报告。",
	LoadTestSaved:       "已保存压测配置",
	LoadTestExported:    "已导出压测报告",

	EditorFind:          "查找",
	EditorFindHint:      "查找内容",
	EditorReplace:       "替换",
	EditorReplaceOne:    "替换当前",
	EditorReplaceAll:    "全部替换",
	EditorCase:          "区分大小写",
	EditorFoldAll:       "折叠块",
	EditorUnfoldAll:     "全部展开",
	EditorFoldLine:      "折叠 %s（第 %d 行）",
	EditorUnfoldLine:    "展开 %s（第 %d 行）",
	EditorMatches:       "匹配",
	EditorWord:          "全词匹配",
	EditorWrap:          "自动换行",
	EditorPrevMatch:     "上一处",
	EditorNextMatch:     "下一处",
	EditorCloseFind:     "关闭搜索",
	EditorReplaceToggle: "展开替换",
	EditorMatchCount:    "%d/%d",
	EditorDropFiles:     "拖拽或选择文件上传",
	EditorDropHint:      "支持将本地文件附加到当前请求体",
	EditorFileAttached:  "已附加文件",
}

var p3En = P3Features{
	LoadTestTitle:       "Load Test",
	LoadTestNewPlan:     "New Plan",
	LoadTestSavePlan:    "Save Plan",
	LoadTestRun:         "Start Load Test",
	LoadTestStop:        "Stop",
	LoadTestRunning:     "Load test running…",
	LoadTestStopping:    "Stopping load test…",
	LoadTestStopped:     "Load test stopped · partial results",
	LoadTestCompleted:   "Load test completed",
	LoadTestFailed:      "Load test failed",
	LoadTestByDuration:  "By Duration",
	LoadTestByIteration: "By Iteration Count",
	LoadTestIterations:  "Iterations per VU",
	LoadTestBadNumber:   "%s must be a supported integer of at least %d.",
	LoadTestBadSpike:    "Peak VUs must be at least the baseline VUs.",
	LoadTestBadMode:     "Choose a supported load mode.",
	LoadTestBadTarget:   "Enter a valid HTTP or HTTPS address for step %d.",
	LoadTestBadWorker:   "Enter a valid HTTP or HTTPS base URL for worker %d.",
	LoadTestExportJSON:  "Export JSON",
	LoadTestExportCSV:   "Export CSV",
	LoadTestMode:        "Load Mode",
	LoadTestModeFixed:   "Fixed",
	LoadTestModeRampUp:  "Ramp-up",
	LoadTestModeStairs:  "Stairs",
	LoadTestModeSpike:   "Spike",
	LoadTestPlanName:    "Plan Name",
	LoadTestConcurrency: "Concurrency (VUs)",
	LoadTestDurationMs:  "Duration (ms)",
	LoadTestRampUpMs:    "Ramp-up (ms)",
	LoadTestStairSteps:  "Stair Steps",
	LoadTestStairHoldMs: "Hold per Step (ms)",
	LoadTestSpikeBase:   "Base VUs",
	LoadTestSpikePeak:   "Peak VUs",
	LoadTestSpikeAtMs:   "Spike At (ms)",
	LoadTestSpikeDurMs:  "Spike Duration (ms)",
	LoadTestSteps:       "Scenario Steps",
	LoadTestAddStep:     "Add Step",
	LoadTestImportTab:   "Import Active Tab",
	LoadTestStepURL:     "Target URL",
	LoadTestThinkMs:     "Think Time (ms)",
	LoadTestExtractors:  "Extractors",
	LoadTestWorkers:     "Distributed Workers",
	LoadTestWorkersHint: "Optional comma-separated worker URLs (e.g. http://127.0.0.1:9091)",
	LoadTestTotalReqs:   "Total Requests",
	LoadTestTPS:         "TPS",
	LoadTestErrorRate:   "Error Rate",
	LoadTestAvgMs:       "Avg Latency",
	LoadTestP50:         "P50",
	LoadTestP90:         "P90",
	LoadTestP95:         "P95",
	LoadTestP99:         "P99",
	LoadTestMaxMs:       "Max Latency",
	LoadTestTrend:       "Throughput Trend (req/s)",
	LoadTestResultTree:  "Result Tree (latest 200)",
	LoadTestNoResults:   "Click Start Load Test to inspect live metrics and report.",
	LoadTestSaved:       "Load test plan saved",
	LoadTestExported:    "Load test report exported",

	EditorFind:          "Find",
	EditorFindHint:      "Find what",
	EditorReplace:       "Replace",
	EditorReplaceOne:    "Replace",
	EditorReplaceAll:    "Replace All",
	EditorCase:          "Match Case",
	EditorFoldAll:       "Fold Blocks",
	EditorUnfoldAll:     "Unfold All",
	EditorFoldLine:      "Collapse %s (line %d)",
	EditorUnfoldLine:    "Expand %s (line %d)",
	EditorMatches:       "Matches",
	EditorWord:          "Whole Word",
	EditorWrap:          "Wrap lines",
	EditorPrevMatch:     "Previous match",
	EditorNextMatch:     "Next match",
	EditorCloseFind:     "Close search",
	EditorReplaceToggle: "Toggle replace",
	EditorMatchCount:    "%d/%d",
	EditorDropFiles:     "Drop or Choose File to Upload",
	EditorDropHint:      "Attach local files directly to the request body",
	EditorFileAttached:  "File attached",
}
