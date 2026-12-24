# apix

本地运行、无需账号的 API 调试客户端。使用 Go 与 [Viva](https://github.com/vivaui/viva) 图形框架编写：纯 Go 自绘 UI，**没有 WebView、没有 Electron**，单个原生二进制即可运行。界面为中英双语（默认中文），支持浅色 / 深色 / 跟随系统主题，采用紧凑工作台布局：左侧导航 rail、集合侧栏、多标签请求编辑器、响应区与右侧功能 rail。

## 功能一览

- **请求类型**：HTTP/HTTPS、GraphQL、SSE（服务器推送事件）、WebSocket、gRPC（unary）、SOAP 1.1 / 1.2。
- **集合与目录**：树形集合 / 文件夹 / 请求管理，侧栏按名称筛选、批量编辑；多标签页保留各自草稿；首次启动自动创建一个集合。
- **变量系统**：全局 / 集合 / 环境三级变量＋运行捕获变量，9 个内置动态变量（`{{$uuid}}`、`{{$timestamp}}` 等）；右栏「请求中的变量」面板可按分组查看、过滤使用中变量、一键复制。
- **认证**：请求级与集合 / 文件夹级共享认证（Bearer、Basic、Digest、API Key），支持继承与「None」隔断；跨域重定向自动剥离凭据头。
- **脚本**：请求前脚本与响应测试脚本，otto（ES5）沙箱、单脚本 2 秒上限，支持本地 `require()` 模块与响应字段捕获规则。
- **响应查看**：美化 / 原始 / 预览三种 body 视图，响应头表格、Cookies、网络日志、时间线瀑布图、测试结果、SSE 事件流。
- **代码片段**：一键生成 cURL、Go、Python、JavaScript 可运行代码（变量按发送管线解析）。
- **导入**：apix 原生、Postman Collection v2.0/v2.1、Postman 环境、Swagger 2.0 / OpenAPI 3.0/3.1 JSON（含 URL 导入）、HAR 1.2、单条 curl；全部走「审查 → 确认」流程。
- **导出与分享**：原生集合 / 环境导出；分享模板支持 apix 模板、Postman v2.1、Hurl、k6 单流程脚本（自动替换凭据为占位变量）。
- **集合运行器**：串行深度优先运行，CSV/JSON 数据驱动、Cookie 会话、失败即停；配套无头 CLI `apix-run`，输出 JSON / JUnit 报告。
- **Mock 服务器**：内置自托管 Mock 服务（GUI 配置＋`apix-mock` 无头运行）。
- **压测**：JMeter 式压测工作台（GUI＋`apix-load`，支持分布式 worker）。
- **功能测试**：跨集合功能测试套件（GUI＋`apix-functional`，JSON / JUnit 报告）。
- **MCP 服务**：`apix-mcp` 以 STDIO JSON-RPC 2.0 向 AI 客户端暴露 apix 能力。
- **同步与备份**：S3 兼容对象存储 / GitHub Gist 加密同步，加密备份信封 `apix-backup-v1`。
- **代理**：全局代理支持 `http://`、`https://`、`socks5://`、`socks5h://`，留空或 `direct` 直连；绕过规则支持主机名、后缀与 CIDR。
- **Cookie 与证书**：按域名持久化的 Cookie 管理器、手动发送的临时 Cookie 会话、按主机匹配的 mTLS 客户端证书（入口均在 设置 > 请求）。
- **历史与统计**：全宽历史页、响应统计面板；历史默认保留 200 条。
- **命令面板**：`⌘K` / `Ctrl+K` 全局搜索请求、历史、环境与命令。
- **其他**：单实例锁、应用内更新检查（校验安装包 SHA-256）。

## 快速开始

需要 **Go 1.26+**。Viva 由 `go tool` 固定在 v0.6.7，无需额外安装 UI 依赖。

```sh
go run ./cmd/apix                                    # 开发运行
go build -ldflags="-s -w" -o bin/apix ./cmd/apix     # release 二进制
go tool viva build                                   # 打包应用（见 go tool viva help build）
```

macOS 需要 Xcode command-line tools（`xcode-select --install`），Viva 的 Metal 桥接依赖它。

## 数据目录

数据保存在用户配置目录下的 `apix`：

- macOS：`~/Library/Application Support/apix`
- Windows：`%AppData%\apix`
- Linux：`~/.config/apix`

设置 `APIX_HOME` 环境变量可改用其他目录。目录结构：

```
settings.json          # 偏好：主题、语言、历史条数、超时、传输开关等
history.json           # 发送历史
collections/<id>.json  # 每个集合一个文件（含目录树、变量、共享认证、脚本）
environments/<id>.json # 共享环境
```

默认值：请求超时 60 秒、历史 200 条、跟随重定向、校验 TLS。加密备份 / 同步使用 `apix-backup-v1` 信封（盐＋nonce＋密文），恢复时校验格式、盐 / nonce 长度与尺寸上限。

## 工作台与导航

- 左 rail（48 px）：接口与设置始终显示。环境、历史默认显示，可隐藏。Mock 服务器、功能测试、压测默认隐藏，在设置或 rail 右键菜单中开启。设置按钮固定在 rail 底部；有可用更新时在顶栏右侧显示更新按钮。
- 顶栏：应用名与全局环境选择器（未选择时使用默认环境）。手动发送使用同一套选定的环境，切换标签、集合或保存请求不会改变选择。空白区域可拖动窗口。新建标签在请求标签栏（`⌘T` / `Ctrl+T`）。
- 侧栏：集合 / 文件夹 / 请求树，顶部可按名称筛选。首次启动会创建名为「我的请求」的集合，并在没有环境时创建一个默认环境。
- 请求编辑器页签：参数、请求头、请求体、认证、脚本、请求设置；URL 栏提供「发送」和「保存」。
- 请求体模式：none、JSON、raw、form-data、urlencoded、binary；JSON/raw 编辑区带浮层查找替换卡片（实时匹配计数、大小写 / 全词开关）。
- 右 rail 三个开关：**接口信息**（集合 / 环境 / 参数概览）、**代码片段**、**请求中的变量**。
- 响应区页签：body、响应头、Cookies、网络日志、时间线、测试、事件（SSE）；请求与响应高度可拖拽调整。
- 宽屏自动显示接口信息 inspector，窄屏自动收起，保证编辑区不被挤占。

## 变量系统

优先级（高 → 低）：运行捕获变量 → 环境变量 → 集合变量 → 全局变量。禁用行不参与解析；未解析的 `{{占位符}}` 会在 URL 栏与历史中保留原样并给出提示。

内置动态变量（每次解析实时求值）：

| 占位符 | 含义 |
| --- | --- |
| `{{$timestamp}}` | 当前时间戳（秒） |
| `{{$timestampMs}}` | 当前时间戳（毫秒） |
| `{{$isoTimestamp}}` | ISO 8601 格式的当前 UTC 时间 |
| `{{$randomInt}}` | 随机整数（0–1000） |
| `{{$uuid}}` / `{{$guid}}` | 随机 UUID v4 |
| `{{$randomBoolean}}` | 随机布尔值 |
| `{{$randomHexColor}}` | 随机十六进制颜色 `#rrggbb` |
| `{{$randomAlphaNumeric}}` | 随机小写字母或数字 |

右栏「请求中的变量」面板按 环境 / 集合 / 全局 / 内置函数 分组展示（徽章＋计数），支持「所有变量 / 使用中」切换（按当前请求实际引用的 `{{name}}` 过滤）、点击行复制值或 `{{引用}}`、刷新重读、收起关闭。

## 请求类型说明

- **GraphQL**：body 选 JSON 并切换 GraphQL 模式；可加载 schema 浏览 Query / Mutation / Subscription 根字段。
- **SSE**：通过「新建 HTTP 请求」发送；若服务端要求，可添加 `Accept: text/event-stream`。收到 `Content-Type: text/event-stream` 响应后，在「事件」页签查看事件流并断开连接。
- **WebSocket**：独立面板，连接 / 发送 / 接收消息流。
- **gRPC**：unary HTTP/2 调用；输入完整 RPC URL（如 `http://localhost:50051/example.Echo/Send`）与十六进制 Protobuf 消息；显示响应字节、gRPC 状态与耗时；消息上限 1 MiB；不支持 streaming、反射与集合运行器。
- **SOAP**：HTTP POST＋可编辑 XML 信封，1.1 / 1.2 两种入口；body 页签可填 SOAP action；不支持 WSDL 导入。

## 认证

集合与文件夹可保存共享 Bearer / Basic / Digest / API Key 凭据；请求设为「继承」时就近取文件夹、再取集合配置，文件夹「None」阻断继承。Digest 支持 MD5、MD5-sess、SHA-256 与 SHA-512-256。显式启用的请求头（含空值）优先于生成的认证。跨域重定向会在该次发送余下阶段剥离 Authorization 与 API Key 头；query 型 API Key 只作用于初始 URL。

凭据以本地明文 JSON 保存（输入框掩码只是展示层），**不是凭据保险库**；分享模板导出会自动替换为占位变量。

## 脚本

请求前脚本与响应测试脚本运行在 otto（ES5）沙箱中，单脚本默认 2 秒上限，可取消。支持本地 `require()` 模块（限定脚本目录、禁止绝对路径与越界）。响应测试可断言状态 / 字段。捕获值在本次运行内供后续请求使用（优先于环境 / 集合变量），配合「失败即停」可串联依赖链。设置 > 请求 中的「持久化脚本变量写回」开关（默认关闭）允许 `pm.environment.set` / `pm.globals.set` 把变更写回活动环境或全局变量存储。

## 响应查看

- **正文搜索**：在编辑器右上角查找，支持区分大小写、全字匹配和正则表达式。
- **时间线**：带偏移的瀑布图展示 DNS / 连接 / TLS / 首字节等阶段耗时。
- **网络日志**：汇总请求 / 响应头与连接诊断。
- **统计面板**：响应时间分布、大小与错误分类汇总。

## 导入与导出

入口：侧栏「添加集合项 (+) > 导入」。粘贴或打开文件后先「审查导入」（格式、目标、计数、兼容提示），逐条确认提示后才「确认导入」；审查阶段不落盘、不发请求、不执行脚本。

支持：apix 原生 schema-v1 集合 / 环境、Postman v2.0/v2.1 集合与环境、Swagger 2.0 / OpenAPI 3.0/3.1 **JSON**（文件或 URL）、HAR 1.2、单条 curl。YAML、Insomnia、批量 dump 不支持。

限制：输入 32 MiB UTF-8、256 层目录、10,000 树节点、100,000 行键值 / 表单、1,024 层 JSON 容器；重复键、未来 schema 版本、不支持的认证（OAuth1/OAuth2/AWS/NTLM 等）会阻断导入并给出提示。Bearer、Basic、Digest、API Key 可以导入。导入实体一律新建 ID，不覆盖现有数据；可选择「追加到现有集合」（独立文件夹，变量冲突阻断）。

Apifox / ApiPost 用户请先在其产品内导出 Postman 格式（或复制单条 curl），再走上述导入；这是兼容通道而非无损迁移。

导出：集合设置 > 概览 > 导出分享模板（apix / Postman v2.1 / Hurl / k6），或原生导出（含集合私有环境与共享认证）。

## 集合运行器与 apix-run

GUI「运行集合」对话框支持：选择环境、文件夹范围、CSV/JSON 数据文件（每行一轮）、本次运行 Cookie 会话、失败即停。

无头 CLI：

```sh
go run ./cmd/apix-run --data-dir ./apix-data --collection 0123456789abcdef
go run ./cmd/apix-run --collection 0123456789abcdef --environment fedcba9876543210 --stop-on-failure
go build -o bin/apix-run ./cmd/apix-run
```

| 参数 | 作用 |
| --- | --- |
| `--collection ID` | 必填，选择 `collections/<ID>.json`（原生 ID，非名称） |
| `--environment ID` | 先查集合私有环境，再查共享环境；默认不用环境 |
| `--folder ID` | 只运行一个文件夹（保存顺序） |
| `--data-file PATH` | CSV/JSON 每行重复运行所选范围 |
| `--data-dir PATH` | 覆盖 `APIX_HOME` 与默认配置目录 |
| `--stop-on-failure` | 失败后后续请求记为 skipped |
| `--cookie-session` | 本次运行携带 Cookie 会话（每轮 / 每数据行新建） |
| `--report-format junit` | 输出 JUnit XML（默认单行 JSON） |

CLI 只读不写：不创建目录、不保存任何设置 / 集合 / 历史。报告只含固定结果码、序号、HTTP 状态、耗时与计数，**不含** URL、头、body、凭据、变量与脚本内容。

| 退出码 | 含义 |
| --- | --- |
| `0` | 全部通过（含空集合）或 help |
| `1` | 传输 / 认证 / 脚本 / 断言失败，或报告写出失败 |
| `2` | 参数无效、数据目录不可用、所选数据非法或缺失 |
| `130` | 父上下文取消（Ctrl+C / SIGTERM） |

JSON 报告示例：

```json
{"version":1,"outcome":"passed","durationNs":1200,"counts":{"total":0,"passed":0,"failed":0,"cancelled":0,"skipped":0},"assertions":{"passed":0,"failed":0},"requests":[]}
```

## Mock、压测、功能测试与 MCP

- **Mock 服务器**：设置页配置路由与响应模板，本机起服务；`go run ./cmd/apix-mock` 无头运行，适合 CI 或服务器托管。
- **压测**：JMeter 式线程组 / 断言 / 报告工作台；`go run ./cmd/apix-load` 无头执行计划或作为分布式 worker 节点加入 master。
- **功能测试**：跨集合编排步骤套件；`go run ./cmd/apix-functional` 无头执行并输出 JSON / JUnit 报告与 CI 退出码。
- **MCP**：`go run ./cmd/apix-mcp` 启动 STDIO JSON-RPC 2.0 MCP Server，供 AI 客户端调用 apix 的集合与发送能力。
- **本地测试服务**：`go run ./cmd/apix-test-service`（默认端口 8787）提供联调用的本地 HTTP 服务。

以上高级页面（Mock / 功能测试 / 压测）默认不在左 rail 显示，可在设置或 rail 右键菜单中开启。

## 同步与安全

- **同步 / 备份**：设置 > 数据 中配置 S3 兼容存储（endpoint / bucket / key / AK/SK）、WebDAV、GitHub / Gitee Gist；内容以 `apix-backup-v1` 加密信封上传，恢复时校验格式与尺寸上限。
- **同步凭据**：服务器密钥与备份密码和同步设置一起保存在本机 `sync-config.json`（原子写入、文件权限 0600、明文存储），因此开启定时上传后重启应用仍会继续；关闭定时上传只会停止自动备份，凭据仍保留在该文件中。
- **Cookie 管理器**（设置 > 请求）：按域名持久化查看 / 新增 / 编辑 / 删除；「启用持久化 Cookie 存储」开关开启后跨请求按域名自动发送和保存 Cookie。手动发送的临时会话独立于运行会话，仅存内存，可一键清空。
- **mTLS**（设置 > 请求）：导入客户端证书与私钥，按目标主机 / 端口匹配启用双向 TLS，可逐条启停。

## 外观与语言

设置 > 外观：浅色 / 深色 / 跟随系统，立即生效并保存，不关闭已开标签；字号与导航项可见性同页配置，可一键恢复被隐藏的导航项。设置 > 请求：默认超时、重定向、TLS 校验等传输开关，以及全局代理、脚本变量写回、持久化 Cookie、Cookie 管理器与 mTLS 证书管理。语言中文 / English 即时切换，全部界面字符串集中在 `internal/i18n`（每功能一个文件，中英双份）。

## 命令面板

`⌘K`（macOS）/ `Ctrl+K`（其他平台）打开全局搜索：跨集合请求、历史、环境与命令（新建请求 / 新建集合 / 导入 / 切换主题 / 切换语言 / 设置等），方向键选择、回车执行、Esc 关闭。

## 目录结构

```
cmd/
  apix/               GUI 主程序：装配服务并开窗
  apix-run/           无头集合运行 CLI（JSON / JUnit 报告）
  apix-mock/          无头 Mock 服务器
  apix-load/          无头压测 / 分布式 worker
  apix-functional/    无头跨集合功能测试
  apix-mcp/           STDIO MCP Server
  apix-test-service/  本地联调测试服务
internal/
  model/              纯数据类型（Request、Response、Collection、Environment…）
  storage/            数据目录、原子 JSON 读写、ID
  vars/               {{变量}} 解析与内置动态变量
  service/            服务接口（UI 与后端的契约）
    fake/             内存实现，供测试
    request/          HTTP 发送
    store/            历史 / 集合 / 环境 / 设置落盘
  gui/                Viva UI：app.go 为外壳，每功能一个文件
    themes/           浅 / 深色板与共享度量
    icons/            Lucide 图标（ISC），go tool viva icons 生成
  i18n/               全部用户可见字符串，zh + en
  importer/           有界导入（原生 / Postman / Swagger / HAR / curl）
  shareexport/        分享模板导出
  script/             otto ES5 脚本沙箱与本地模块
  runner/             集合运行器（GUI 与 CLI 共用）
  execution/          不依赖 GUI / 落盘的单请求执行核心
  auth/               认证继承与解析
  cookies/ mtls/      Cookie 存储与客户端证书
  globals/            全局变量存储
  netlog/ stats/      网络日志与统计
  netproxy/           全局代理与绕过规则
  format/             HTTP 响应纯展示助手（美化 / 预览）
  responsejson/       JSON 视图 / 对比 / 字段工具
  responseexample/    响应示例
  preview/            变量与认证解析快照
  websocket/ grpcclient/  WebSocket 与 gRPC 客户端
  mockserver/ loadtest/ functional/  Mock、压测、功能测试
  mcp/                MCP JSON-RPC 实现
  workspace/          MCP 的已有工作区目录读取
  syncing/ s3/ gist/ cloudsync/  加密同步与远端
  update/             更新检查与安装助手
  singleinstance/     单实例锁
scripts/              build.sh（macOS）/ build.ps1（Windows）/ build-linux.sh / install-nsis.ps1
assets/               应用图标 SVG / PNG（嵌入二进制）
html/                 官网（首页、更新日志）；版本与下载地址来自 html/update.json
```

界面通过 `service.Services` 读写历史、集合、环境与设置。一次发送先由 `execution.Plan` 解析继承认证、脚本和传输选项，再交给 `RequestService`。网络调用走 `ui.Effect`，在 UI 线程外执行、可取消。GUI 测试使用 Viva 无头 driver（`internal/gui/harness_test.go`），不开真窗、不访问外网。

## 开发检查

```sh
gofmt -l . && go vet ./... && go tool viva vet ./... && go test ./... -count=1
```

新增图标：把 Lucide SVG 放入 `internal/gui/icons/svg/`，在该目录执行
`go tool viva icons -o icons.go -pkg icons -license LICENSE-lucide.txt svg`，并提交 SVG 与生成的 `icons.go`。

## 打包与发布

应用标识、版本、图标、输出目录与 macOS 最低版本在 [`viva.toml`](viva.toml)。

### 发版流程

1. 检查工作区，将 `main` 快进同步到 `origin/main`。每次发版都递增版本号，优先使用指定版本，未指定时递增补丁版本。
2. 在同一次改动中同步应用和官网版本。
   - 修改 [`viva.toml`](viva.toml) 的 `[app] version` 和 [`internal/update/update.go`](internal/update/update.go) 的 `Current`。
   - 修改 [`html/update.json`](html/update.json) 的版本、日期、标题、更新说明、`downloadUrl` 和 `assets`，将上一版记录移入 `history`。下载地址使用现有的 HTTPS 下载域名和 `/apix/<版本号>/` 目录。
   - 同步 [`html/index.html`](html/index.html) 的版本、日期、说明和下载链接，以及 [`html/changelog.html`](html/changelog.html) 的版本导航和更新记录。
3. 从同一份源码为 `amd64`（x64）和 `arm64` 构建产品包。按下方命令打包，把发布文件集中到仓库根目录的 `发版/<版本号>/`。

   | 平台 | 每种架构的文件名 |
   | --- | --- |
   | macOS | `apix-<版本号>-darwin-<架构>.dmg`、`apix-<版本号>-darwin-<架构>.zip` |
   | Windows | `apix-<版本号>-windows-<架构>-setup.exe`、`apix-<版本号>-windows-<架构>.zip` |
   | Linux | `apix-<版本号>-linux-<架构>.tar.gz` |

   目录根部共放 10 个包和 10 个同名 `.sha256` 文件。macOS 更新 ZIP 的根目录应为 `apix.app`，Windows ZIP 应包含根目录下的 `apix.exe`。将 `html/` 下的 `index.html`、`changelog.html`、`style.css`、`site.js`、`icon.png`、`update.json` 和 `_headers` 复制到同一版本目录下的 `site/`，供手动部署官网。
4. 执行上方的开发检查和 `npm --prefix html test`。核对应用版本、JSON、下载文件名和各包架构，检查归档能正常读取。在版本目录用 `shasum -a 256 <包名> > <包名>.sha256` 逐包生成校验文件，再用 `shasum -a 256 -c -- *.sha256` 复验。
5. 将应用版本、更新源和官网改动放进同一个发布提交，推送到 `origin/main`。安装包、校验文件和静态站副本留在被 Git 忽略的 `发版/` 中。交付时提供版本目录并说明验证结果。
6. 手动部署时，先将目录根部的 10 个包及校验文件上传到 R2 的 `apix/<版本号>/`，确认下载可用，再将 `site/` 内的文件上传到官网根目录。最后读取线上 `update.json`，确认返回新版本，应用内更新能找到对应的 ZIP 及校验文件。

### 各平台打包命令

| 主机 | 命令 | 产物 |
| --- | --- | --- |
| macOS | `sh ./scripts/build.sh [arm64\|amd64]` | `apix`、`apix.app`、DMG、更新用 app ZIP |
| Windows | `./scripts/build.ps1 -Arch <架构>`（PowerShell） | NSIS 安装包、`apix.exe`、便携 ZIP |
| Linux | `sh ./scripts/build-linux.sh [arm64\|amd64]` | 原生二进制 / 包 |

Windows 安装包需要 NSIS（`winget install --id NSIS.NSIS --exact`，或设置 `NSIS_HOME`）；安装为当前用户、无需管理员权限。macOS 不能从 Windows 交叉打包（Viva 要求 macOS 主机）。产物默认**未签名**：macOS Gatekeeper / Windows SmartScreen 可能拦截，签名凭据见 `go tool viva help package`。

应用内更新：设置 > 关于 > 检查更新 → 下载更新 → 安装并重启；安装前校验官方 release 资产的字节长度与 SHA-256，失败时尝试回滚旧程序。用户数据与程序分离，更新前请保存未保存的编辑。

## 开源许可证

apix 采用 [MIT 许可证](LICENSE)。
