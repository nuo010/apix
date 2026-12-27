package i18n

// Runner holds the localized command-line help.
type Runner struct {
	Help string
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

串行运行原生 apix 文件夹。默认不选择环境。
数据目录：依次使用 --data-dir、APIX_HOME、用户配置目录/apix。
仅读取现有数据；不保存设置、历史记录、文件夹或环境。
会执行原生前置脚本和测试脚本；可能读取并发送已启用的上传文件。
--folder 按原生文件夹 ID 限定范围。--data-file 按 CSV 或 JSON 文件的行顺序迭代。
--cookie-session 为每次迭代启用独立的临时 Cookie 会话。
标准输出：运行后输出一份安全报告，包括取消的运行。默认 JSON（版本 1），可选 JUnit XML。
标准错误：仅输出固定诊断代码。输入错误不生成报告。
退出码：0 全部通过或帮助，1 运行失败或报告写入失败，2 用法或加载错误，130 已取消。
需要读取退出码时请使用编译后的程序；go run 可能包装非零退出状态。
使用 -h 或 --help 查看帮助。
`,
}

var runnerEn = Runner{
	Help: `Usage: apix-run --collection ID [--folder ID] [--environment ID] [--data-dir DIR]
                      [--data-file FILE] [--report-format json|junit] [--cookie-session] [--stop-on-failure]

Runs a native apix folder serially. No environment is selected by default.
Data directory: --data-dir, then APIX_HOME, then the user config directory/apix.
Reads existing data only; never saves settings, history, folders or environments.
Native pre-request/test scripts execute; enabled upload files may be read and sent.
--folder limits the run to a native folder ID. --data-file runs each CSV or JSON row in order.
--cookie-session uses a fresh temporary cookie session for each iteration.
Stdout: one safe report after a run, including cancellation. Defaults to JSON (version 1). JUnit XML is optional.
Stderr: fixed diagnostics only. Input errors produce no report.
Exit codes: 0 passed/help, 1 run/report-write failure, 2 usage/load error, 130 cancelled.
Use a built binary when consuming exit codes; go run may wrap nonzero exit status.
Use -h or --help to show this help.
`,
}
