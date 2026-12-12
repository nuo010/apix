package i18n

// P3Features holds labels for load tests and editor enhancements.
type P3Features struct {
	// Load Test
	LoadTestTitle               string
	LoadTestNewPlan             string
	LoadTestSavePlan            string
	LoadTestRun                 string
	LoadTestStop                string
	LoadTestRunning             string
	LoadTestStopping            string
	LoadTestStopped             string
	LoadTestCompleted           string
	LoadTestFailed              string
	LoadTestByDuration          string
	LoadTestByIteration         string
	LoadTestBadNumber           string
	LoadTestBadSpike            string
	LoadTestBadMode             string
	LoadTestBadTarget           string
	LoadTestBadWorker           string
	LoadTestExportJSON          string
	LoadTestExportCSV           string
	LoadTestMode                string
	LoadTestModeFixed           string
	LoadTestModeRampUp          string
	LoadTestModeStairs          string
	LoadTestModeSpike           string
	LoadTestPlanName            string
	LoadTestConcurrency         string
	LoadTestDurationMs          string
	LoadTestRampUpMs            string
	LoadTestStairSteps          string
	LoadTestStairHoldMs         string
	LoadTestSpikeBase           string
	LoadTestSpikePeak           string
	LoadTestSpikeAtMs           string
	LoadTestSpikeDurMs          string
	LoadTestSteps               string
	LoadTestAddStep             string
	LoadTestImportTab           string
	LoadTestStepURL             string
	LoadTestThinkMs             string
	LoadTestExtractors          string
	LoadTestWorkers             string
	LoadTestWorkersHint         string
	LoadTestTotalReqs           string
	LoadTestTPS                 string
	LoadTestErrorRate           string
	LoadTestAvgMs               string
	LoadTestP50                 string
	LoadTestP90                 string
	LoadTestP95                 string
	LoadTestP99                 string
	LoadTestMaxMs               string
	LoadTestTrend               string
	LoadTestResultTree          string
	LoadTestNoResults           string
	LoadTestSaved               string
	LoadTestExported            string
	LoadTestTree                string
	LoadTestThreadGroup         string
	LoadTestDuplicate           string
	LoadTestRename              string
	LoadTestDeletePlan          string
	LoadTestDeleteConfirm       string
	LoadTestDeleteConfirmAction string
	LoadTestTrendTab            string
	LoadTestReportTab           string
	LoadTestResultsTab          string
	LoadTestRemote              string
	LoadTestIterations          string
	LoadTestExecMode            string
	LoadTestByCount             string
	LoadTestByTime              string
	LoadTestGrace               string
	LoadTestTrendEmpty          string
	LoadTestTrendHint           string
	LoadTestParams              string
	LoadTestKey                 string
	LoadTestValue               string
	LoadTestNote                string
	LoadTestTrendOn             string
	LoadTestHeaders             string
	LoadTestBody                string
	LoadTestSettings            string
	LoadTestExtractorName       string
	LoadTestExtractorPath       string
	LoadTestSuccessCount        string
	LoadTestFailureCount        string
	LoadTestUsersNow            string
	LoadTestSeconds             string
	LoadTestEfficient           string
	LoadTestEfficientHint       string
	LoadTestReportLive          string
	LoadTestReportEnd           string
	LoadTestReportWait          string
	LoadTestSearch              string
	LoadTestSearchHint          string
	LoadTestSentRate            string
	LoadTestRecvRate            string
	LoadTestAPI                 string
	LoadTestPhases              string
	LoadTestRequestsNow         string
	LoadTestColTime             string
	LoadTestColUser             string
	LoadTestColName             string
	LoadTestColMethod           string
	LoadTestColStatus           string
	LoadTestColLatency          string
	LoadTestColBytes            string
	LoadTestColError            string
	LoadTestAddGroup            string
	LoadTestDeleteNode          string
	LoadTestBodyText            string
	LoadTestSpikeDown           string
	LoadTestStartUsers          string
	LoadTestRequestName         string
	LoadTestNoEnabled           string
	LoadTestGroupName           string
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
	LoadTestTitle:               "性能压测",
	LoadTestNewPlan:             "新建计划",
	LoadTestSavePlan:            "保存计划",
	LoadTestRun:                 "开始压测",
	LoadTestStop:                "停止压测",
	LoadTestRunning:             "运行中",
	LoadTestStopping:            "正在停止压测…",
	LoadTestStopped:             "已停止",
	LoadTestCompleted:           "已完成",
	LoadTestFailed:              "失败",
	LoadTestByDuration:          "按时长",
	LoadTestByIteration:         "按迭代次数",
	LoadTestBadNumber:           "「%s」请输入不小于 %d 且在支持范围内的整数。",
	LoadTestBadSpike:            "最高用户数不能小于最低用户数。",
	LoadTestBadMode:             "请选择有效的负载模式。",
	LoadTestBadTarget:           "请为第 %d 个步骤填写有效的 HTTP 或 HTTPS 地址。",
	LoadTestBadWorker:           "第 %d 个 Worker 地址无效，请填写 HTTP 或 HTTPS 基础地址。",
	LoadTestExportJSON:          "导出 JSON",
	LoadTestExportCSV:           "导出 CSV",
	LoadTestMode:                "线程模式",
	LoadTestModeFixed:           "固定线程数",
	LoadTestModeRampUp:          "递增",
	LoadTestModeStairs:          "阶梯",
	LoadTestModeSpike:           "尖刺",
	LoadTestPlanName:            "计划名称",
	LoadTestConcurrency:         "用户数",
	LoadTestDurationMs:          "持续时间 (秒)",
	LoadTestRampUpMs:            "递增时长 (秒)",
	LoadTestStairSteps:          "阶梯步长",
	LoadTestStairHoldMs:         "每阶保持 (秒)",
	LoadTestSpikeBase:           "最低用户数",
	LoadTestSpikePeak:           "最高用户数",
	LoadTestSpikeAtMs:           "爬升时间 (秒)",
	LoadTestSpikeDurMs:          "保持时间 (秒)",
	LoadTestSteps:               "压测步骤",
	LoadTestAddStep:             "添加请求",
	LoadTestImportTab:           "导入当前请求",
	LoadTestStepURL:             "目标 URL",
	LoadTestThinkMs:             "思考时间 (毫秒)",
	LoadTestExtractors:          "提取器",
	LoadTestWorkers:             "分布式 Worker 节点",
	LoadTestWorkersHint:         "可选，逗号分隔的 Worker URL（如 http://127.0.0.1:9091）",
	LoadTestTotalReqs:           "总请求数",
	LoadTestTPS:                 "TPS",
	LoadTestErrorRate:           "错误率",
	LoadTestAvgMs:               "平均耗时",
	LoadTestP50:                 "P50",
	LoadTestP90:                 "P90",
	LoadTestP95:                 "P95",
	LoadTestP99:                 "P99",
	LoadTestMaxMs:               "最大耗时",
	LoadTestTrend:               "实时趋势（按秒请求量）",
	LoadTestResultTree:          "采样明细",
	LoadTestNoResults:           "点击「开始压测」以查看实时指标与报告。",
	LoadTestSaved:               "已保存压测配置",
	LoadTestExported:            "已导出压测报告",
	LoadTestTree:                "测试计划",
	LoadTestThreadGroup:         "线程组",
	LoadTestDuplicate:           "复制计划",
	LoadTestRename:              "重命名",
	LoadTestDeletePlan:          "删除计划",
	LoadTestDeleteConfirm:       "删除「%s」后无法恢复。",
	LoadTestDeleteConfirmAction: "确认删除",
	LoadTestTrendTab:            "趋势",
	LoadTestReportTab:           "报表",
	LoadTestResultsTab:          "结果表",
	LoadTestRemote:              "远程执行",
	LoadTestIterations:          "循环次数",
	LoadTestExecMode:            "执行方式",
	LoadTestByCount:             "次数",
	LoadTestByTime:              "时间",
	LoadTestGrace:               "完成等待 (秒)",
	LoadTestTrendEmpty:          "趋势图将在采样后显示",
	LoadTestTrendHint:           "启动压测后，这里会显示用户数、QPS 和响应时间",
	LoadTestParams:              "参数",
	LoadTestKey:                 "键",
	LoadTestValue:               "值",
	LoadTestNote:                "说明",
	LoadTestTrendOn:             "启用趋势",
	LoadTestHeaders:             "请求头",
	LoadTestBody:                "请求体",
	LoadTestSettings:            "设置",
	LoadTestExtractorName:       "变量名",
	LoadTestExtractorPath:       "提取路径",
	LoadTestSuccessCount:        "成功数",
	LoadTestFailureCount:        "失败数",
	LoadTestUsersNow:            "用户",
	LoadTestSeconds:             "秒",
	LoadTestEfficient:           "高效模式",
	LoadTestEfficientHint:       "只保留失败和慢请求明细",
	LoadTestReportLive:          "实时刷新",
	LoadTestReportEnd:           "结束刷新",
	LoadTestReportWait:          "报表将在运行结束后刷新",
	LoadTestSearch:              "搜索结果",
	LoadTestSearchHint:          "名称、方法、状态码或错误",
	LoadTestSentRate:            "发送",
	LoadTestRecvRate:            "接收",
	LoadTestAPI:                 "接口",
	LoadTestPhases:              "阶段",
	LoadTestRequestsNow:         "请求",
	LoadTestColTime:             "时间",
	LoadTestColUser:             "用户",
	LoadTestColName:             "名称",
	LoadTestColMethod:           "方法",
	LoadTestColStatus:           "状态码",
	LoadTestColLatency:          "耗时",
	LoadTestColBytes:            "字节",
	LoadTestColError:            "错误",
	LoadTestAddGroup:            "添加线程组",
	LoadTestDeleteNode:          "删除",
	LoadTestBodyText:            "文本",
	LoadTestSpikeDown:           "回落时间 (秒)",
	LoadTestStartUsers:          "起始用户数",
	LoadTestRequestName:         "请求",
	LoadTestNoEnabled:           "请至少启用一个线程组。",
	LoadTestGroupName:           "线程组名称",
	EditorFind:                  "查找",
	EditorFindHint:              "查找内容",
	EditorReplace:               "替换",
	EditorReplaceOne:            "替换当前",
	EditorReplaceAll:            "全部替换",
	EditorCase:                  "区分大小写",
	EditorFoldAll:               "折叠块",
	EditorUnfoldAll:             "全部展开",
	EditorFoldLine:              "折叠 %s（第 %d 行）",
	EditorUnfoldLine:            "展开 %s（第 %d 行）",
	EditorMatches:               "匹配",
	EditorWord:                  "全词匹配",
	EditorWrap:                  "自动换行",
	EditorPrevMatch:             "上一处",
	EditorNextMatch:             "下一处",
	EditorCloseFind:             "关闭搜索",
	EditorReplaceToggle:         "展开替换",
	EditorMatchCount:            "%d/%d",
	EditorDropFiles:             "拖拽或选择文件上传",
	EditorDropHint:              "支持将本地文件附加到当前请求体",
	EditorFileAttached:          "已附加文件",
}

var p3En = P3Features{
	LoadTestTitle:               "Load Test",
	LoadTestNewPlan:             "New Plan",
	LoadTestSavePlan:            "Save Plan",
	LoadTestRun:                 "Start Load Test",
	LoadTestStop:                "Stop",
	LoadTestRunning:             "Running",
	LoadTestStopping:            "Stopping load test…",
	LoadTestStopped:             "Stopped",
	LoadTestCompleted:           "Completed",
	LoadTestFailed:              "Failed",
	LoadTestByDuration:          "By Duration",
	LoadTestByIteration:         "By Iteration Count",
	LoadTestBadNumber:           "%s must be a supported integer of at least %d.",
	LoadTestBadSpike:            "Max users cannot be less than min users.",
	LoadTestBadMode:             "Choose a valid load mode.",
	LoadTestBadTarget:           "Step %d needs a valid HTTP or HTTPS URL.",
	LoadTestBadWorker:           "Worker %d needs a valid HTTP or HTTPS base URL.",
	LoadTestExportJSON:          "Export JSON",
	LoadTestExportCSV:           "Export CSV",
	LoadTestMode:                "Thread mode",
	LoadTestModeFixed:           "Fixed threads",
	LoadTestModeRampUp:          "Ramp-up",
	LoadTestModeStairs:          "Stairs",
	LoadTestModeSpike:           "Spike",
	LoadTestPlanName:            "Plan Name",
	LoadTestConcurrency:         "Users",
	LoadTestDurationMs:          "Duration (sec)",
	LoadTestRampUpMs:            "Ramp-up (sec)",
	LoadTestStairSteps:          "Step size",
	LoadTestStairHoldMs:         "Hold per step (sec)",
	LoadTestSpikeBase:           "Min users",
	LoadTestSpikePeak:           "Max users",
	LoadTestSpikeAtMs:           "Ramp-up (sec)",
	LoadTestSpikeDurMs:          "Hold (sec)",
	LoadTestSteps:               "Scenario Steps",
	LoadTestAddStep:             "Add request",
	LoadTestImportTab:           "Import Active Tab",
	LoadTestStepURL:             "Target URL",
	LoadTestThinkMs:             "Think time (ms)",
	LoadTestExtractors:          "Extractors",
	LoadTestWorkers:             "Distributed Workers",
	LoadTestWorkersHint:         "Optional comma-separated worker URLs (e.g. http://127.0.0.1:9091)",
	LoadTestTotalReqs:           "Total Requests",
	LoadTestTPS:                 "TPS",
	LoadTestErrorRate:           "Error Rate",
	LoadTestAvgMs:               "Avg Latency",
	LoadTestP50:                 "P50",
	LoadTestP90:                 "P90",
	LoadTestP95:                 "P95",
	LoadTestP99:                 "P99",
	LoadTestMaxMs:               "Max Latency",
	LoadTestTrend:               "Throughput Trend (req/s)",
	LoadTestResultTree:          "Samples",
	LoadTestNoResults:           "Click Start Load Test to inspect live metrics and report.",
	LoadTestSaved:               "Load test plan saved",
	LoadTestExported:            "Load test report exported",
	LoadTestTree:                "Test Plan",
	LoadTestThreadGroup:         "Thread Group",
	LoadTestDuplicate:           "Duplicate Plan",
	LoadTestRename:              "Rename",
	LoadTestDeletePlan:          "Delete Plan",
	LoadTestDeleteConfirm:       "Deleting %q cannot be undone.",
	LoadTestDeleteConfirmAction: "Delete",
	LoadTestTrendTab:            "Trend",
	LoadTestReportTab:           "Report",
	LoadTestResultsTab:          "Result table",
	LoadTestRemote:              "Remote",
	LoadTestIterations:          "Loops",
	LoadTestExecMode:            "Run by",
	LoadTestByCount:             "Count",
	LoadTestByTime:              "Time",
	LoadTestGrace:               "Finish wait (sec)",
	LoadTestTrendEmpty:          "The trend chart appears after sampling",
	LoadTestTrendHint:           "After the run starts, users, QPS and response time appear here",
	LoadTestParams:              "Params",
	LoadTestKey:                 "Key",
	LoadTestValue:               "Value",
	LoadTestNote:                "Description",
	LoadTestTrendOn:             "Enable trend",
	LoadTestHeaders:             "Headers",
	LoadTestBody:                "Body",
	LoadTestSettings:            "Settings",
	LoadTestExtractorName:       "Variable",
	LoadTestExtractorPath:       "Extract path",
	LoadTestSuccessCount:        "Successes",
	LoadTestFailureCount:        "Failures",
	LoadTestUsersNow:            "Users",
	LoadTestSeconds:             "sec",
	LoadTestEfficient:           "Compact details",
	LoadTestEfficientHint:       "Keep only failed and slow requests",
	LoadTestReportLive:          "Live",
	LoadTestReportEnd:           "At end",
	LoadTestReportWait:          "The report appears when the run finishes",
	LoadTestSearch:              "Search results",
	LoadTestSearchHint:          "Name, method, status or error",
	LoadTestSentRate:            "Sent",
	LoadTestRecvRate:            "Received",
	LoadTestAPI:                 "API",
	LoadTestPhases:              "Phases",
	LoadTestRequestsNow:         "Requests",
	LoadTestColTime:             "Time",
	LoadTestColUser:             "User",
	LoadTestColName:             "Name",
	LoadTestColMethod:           "Method",
	LoadTestColStatus:           "Status",
	LoadTestColLatency:          "Latency",
	LoadTestColBytes:            "Bytes",
	LoadTestColError:            "Error",
	LoadTestAddGroup:            "Add thread group",
	LoadTestDeleteNode:          "Delete",
	LoadTestBodyText:            "Text",
	LoadTestSpikeDown:           "Ramp-down (sec)",
	LoadTestStartUsers:          "Start users",
	LoadTestRequestName:         "Request",
	LoadTestNoEnabled:           "Enable at least one thread group.",
	LoadTestGroupName:           "Thread group name",
	EditorFind:                  "Find",
	EditorFindHint:              "Find what",
	EditorReplace:               "Replace",
	EditorReplaceOne:            "Replace",
	EditorReplaceAll:            "Replace All",
	EditorCase:                  "Match Case",
	EditorFoldAll:               "Fold Blocks",
	EditorUnfoldAll:             "Unfold All",
	EditorFoldLine:              "Collapse %s (line %d)",
	EditorUnfoldLine:            "Expand %s (line %d)",
	EditorMatches:               "Matches",
	EditorWord:                  "Whole Word",
	EditorWrap:                  "Wrap lines",
	EditorPrevMatch:             "Previous match",
	EditorNextMatch:             "Next match",
	EditorCloseFind:             "Close search",
	EditorReplaceToggle:         "Toggle replace",
	EditorMatchCount:            "%d/%d",
	EditorDropFiles:             "Drop or Choose File to Upload",
	EditorDropHint:              "Attach local files directly to the request body",
	EditorFileAttached:          "File attached",
}
