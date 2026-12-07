package i18n

// Runner holds human-facing runner setup and CLI text.
type Runner struct {
	Help, Scope, WholeCollection, MissingFolder, FolderPath string
	BrowseData, ClearData, DataSelected, InvalidData        string
	IterationLimit, Iterations, Iteration, IterationRows    string
	EmptyScope                                              string
	CollectionTarget, TargetChanged, UnavailableChoice      string
	Preset, CustomPreset, PresetName                        string
	SavePreset, UpdatePreset, DeletePreset, RetryPresets    string
	LoadingPresets, WritingPresets, PresetLoadError         string
	PresetWriteError, EmptyPresetName, DuplicatePresetName  string
	PresetUnavailable                                       string
}

// RunnerFor returns runner strings without requiring data access.
// As with For, unsupported languages fall back to Chinese.
func RunnerFor(lang Lang) Runner {
	if lang == En {
		return runnerEn
	}
	return runnerZh
}

var runnerZh = Runner{
	Help: `用法：apix-run --collection ID [--folder ID] [--environment ID] [--data-dir DIR]
               [--data-file FILE] [--report-format json|junit] [--cookie-session] [--stop-on-failure]

串行运行原生 apix 请求组。默认不选择环境。
数据目录：依次使用 --data-dir、APIX_HOME、用户配置目录/apix。
仅读取现有数据；不保存设置、历史记录、请求组或环境。
会执行原生前置脚本和测试脚本；可能读取并发送已启用的上传文件。
--folder 按原生文件夹 ID 限定范围。--data-file 按 CSV 或 JSON 文件的行顺序迭代。
--cookie-session 为每次迭代启用独立的临时 Cookie 会话。
标准输出：运行后输出一份安全报告，包括取消的运行。默认 JSON（版本 1），可选 JUnit XML。
标准错误：仅输出固定诊断代码。输入错误不生成报告。
退出码：0 全部通过或帮助，1 运行失败或报告写入失败，2 用法或加载错误，130 已取消。
需要读取退出码时请使用编译后的程序；go run 可能包装非零退出状态。
使用 -h 或 --help 查看帮助。
`,
	Scope:               "运行范围",
	WholeCollection:     "整个请求组",
	MissingFolder:       "所选文件夹已不存在，请重新选择运行范围。",
	FolderPath:          "%s / %s",
	BrowseData:          "选择 CSV 或 JSON 数据文件",
	ClearData:           "清除数据文件",
	DataSelected:        "已选择数据文件",
	InvalidData:         "无法读取数据文件，或文件不符合 CSV/JSON 格式和大小限制。",
	IterationLimit:      "数据行数与请求数的乘积不能超过 10,000。",
	Iterations:          "数据迭代：%d",
	Iteration:           "迭代",
	IterationRows:       "请求结果（按运行顺序）",
	EmptyScope:          "所选范围内没有已保存的请求。",
	CollectionTarget:    "请求组：%s",
	TargetChanged:       "运行目标已更改，请核对当前请求组、范围和环境后再次开始。",
	UnavailableChoice:   "已不可用，请重新选择",
	Preset:              "配置预设",
	CustomPreset:        "自定义配置",
	PresetName:          "预设名称",
	SavePreset:          "保存预设",
	UpdatePreset:        "更新预设",
	DeletePreset:        "删除预设",
	RetryPresets:        "重新加载预设",
	LoadingPresets:      "正在加载预设…",
	WritingPresets:      "正在保存预设更改…",
	PresetLoadError:     "无法读取本机预设。可以重试，或手动设置本次运行。",
	PresetWriteError:    "无法保存预设更改，请重试。",
	EmptyPresetName:     "请输入预设名称。",
	DuplicatePresetName: "此请求组中已有同名预设。",
	PresetUnavailable:   "此预设已不存在，请重新加载预设。",
}

var runnerEn = Runner{
	Help: `Usage: apix-run --collection ID [--folder ID] [--environment ID] [--data-dir DIR]
                      [--data-file FILE] [--report-format json|junit] [--cookie-session] [--stop-on-failure]

Runs a native apix request group serially. No environment is selected by default.
Data directory: --data-dir, then APIX_HOME, then the user config directory/apix.
Reads existing data only; never saves settings, history, request groups or environments.
Native pre-request/test scripts execute; enabled upload files may be read and sent.
--folder limits the run to a native folder ID. --data-file runs each CSV or JSON row in order.
--cookie-session uses a fresh temporary cookie session for each iteration.
Stdout: one safe report after a run, including cancellation. Defaults to JSON (version 1). JUnit XML is optional.
Stderr: fixed diagnostics only. Input errors produce no report.
Exit codes: 0 passed/help, 1 run/report-write failure, 2 usage/load error, 130 cancelled.
Use a built binary when consuming exit codes; go run may wrap nonzero exit status.
Use -h or --help to show this help.
`,
	Scope:               "Run scope",
	WholeCollection:     "Whole request group",
	MissingFolder:       "The selected folder no longer exists. Choose a run scope again.",
	FolderPath:          "%s / %s",
	BrowseData:          "Choose CSV or JSON data file",
	ClearData:           "Clear data file",
	DataSelected:        "Data file selected",
	InvalidData:         "The data file could not be read or exceeds the CSV/JSON format or size limits.",
	IterationLimit:      "The number of data rows times the number of requests must be 10,000 or fewer.",
	Iterations:          "Data iterations: %d",
	Iteration:           "Iteration",
	IterationRows:       "Request results in run order",
	EmptyScope:          "There are no saved requests in the selected scope.",
	CollectionTarget:    "Request group: %s",
	TargetChanged:       "The run target changed. Review the request group, scope, and environment, then start again.",
	UnavailableChoice:   "Unavailable. Choose again",
	Preset:              "Configuration preset",
	CustomPreset:        "Custom setup",
	PresetName:          "Preset name",
	SavePreset:          "Save preset",
	UpdatePreset:        "Update preset",
	DeletePreset:        "Delete preset",
	RetryPresets:        "Reload presets",
	LoadingPresets:      "Loading presets…",
	WritingPresets:      "Saving preset changes…",
	PresetLoadError:     "Could not read local presets. Retry or configure this run manually.",
	PresetWriteError:    "Could not save preset changes. Try again.",
	EmptyPresetName:     "Enter a preset name.",
	DuplicatePresetName: "This request group already has a preset with that name.",
	PresetUnavailable:   "This preset no longer exists. Reload presets to continue.",
}
