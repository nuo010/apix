# apix 待实现功能清单（对照 EasyPostman）

对照项目：`https://github.com/lakernote/easy-postman`

本文档整理了当前 apix 相对 EasyPostman 尚未实现的功能，按模块与建议优先级拆分，供后续排期与独立立项参考。

---

## P1 · 高频调试与基础能力补齐

### 1. 变量系统增强（`internal/vars`）
- [ ] **内置动态变量**：支持 `{{$timestamp}}`、`{{$randomInt}}`、`{{$uuid}}` 等常用动态占位符。
- [ ] **变量嵌套引用**：支持在变量值内部引用其他变量（如 `{{baseUrl}}/api/{{version}}`），带循环引用检测与深度上限。
- [ ] **全局变量（Global Variables）**：提供独立于集合和环境的全局作用域，并明确其与集合变量、环境变量、捕获变量的优先级。

### 2. 脚本引擎与 Postman 兼容性增强（`internal/script`）
- [ ] **`pm.sendRequest()`**：支持在请求前/测试脚本中发起额外 HTTP 请求（用于刷新 Token、拉取签名、预热数据等）。
- [ ] **扩展 `pm.*` 作用域与工具方法**：补充 `pm.globals`、`pm.iterationData`、`pm.info`、`pm.cookies` / `pm.cookies.jar()`、`pm.uuid()`、`pm.getTimestamp()`。
- [ ] **请求体与 Query 脚本读写**：支持在脚本中读取和修改 `pm.request.body`、`pm.request.url.query`。
- [ ] **脚本变量持久化写回**：支持按配置允许 `pm.environment.set` / `pm.globals.set` 写回对应作用域（与当前仅当次请求生效或 `captureJSON` 形成明确区分）。
- [ ] **内置常用脚本库与本地模块加载**：内置常用加解密/工具库（如 CryptoJS 等）并支持本地脚本复用（`require()`）。

### 3. HTTP 调试与网络传输（`internal/service/request`、`internal/gui`）
- [ ] **代理配置（Proxy）**：在全局设置与请求级支持配置 HTTP / HTTPS / SOCKS 代理及绕过规则。
- [ ] **客户端证书 / mTLS**：支持导入客户端证书与私钥，按目标主机和端口匹配启用双向 TLS。
- [ ] **持久化 Cookie 管理器**：提供可视化 Cookie 管理面板，支持查看、手动新增、编辑、删除及按域名持久化管理（在现有内存临时 Cookie 会话之上扩展）。
- [ ] **全局网络事件日志**：提供独立的网络事件日志视图，汇总展示请求/响应头、连接阶段耗时与错误诊断。
- [ ] **响应统计汇总面板**：基于历史或运行记录提供响应时间分布、数据大小跟踪、错误自动分类及统计导出。

---

## P2 · 服务端、AI 集成与协作能力

### 4. 内置自托管 Mock Server
- [ ] **Mock Server 管理界面**：在侧栏/工作台提供独立 Mock Server 创建、启停、端口与访问密钥（`x-api-key`）配置。
- [ ] **路由与匹配引擎**：支持关联多个集合或创建独立路由；支持按 method / path / query / header / body 匹配，支持通过 `x-mock-response-id` / `name` / `code` 选择多组 Example。
- [ ] **Code Mock 动态脚本**：支持路由级与全局脚本，提供 `pm.request`、`pm.response`、`pm.state` 动态生成响应。
- [ ] **高级运行选项**：支持 CORS、固定/临时延迟（`x-mock-response-delay`）、会话状态（`x-mock-session-id`）与有界调用日志。
- [ ] **无头 Mock CLI（`mock run`）**：支持在服务器或 CI 环境中以无界面方式直接托管工作区内的 Mock 服务。

### 5. 内置 MCP Server（AI 客户端集成）
- [ ] **标准 STDIO MCP Server**：提供可直接接入 Codex、Claude Desktop、Cursor 等本地 AI 客户端的 MCP 服务入口。
- [ ] **只读发现能力**：支持列出工作区/集合/环境/已保存请求（环境列表不暴露明文变量值）。
- [ ] **受控执行能力**：支持通过 `run_request`、`run_collection` 按次指定集合与环境执行已保存的 HTTP 请求，支持一次性内存态 `environmentOverrides`，不修改桌面端当前选择，并对响应体大小与敏感信息做脱敏上限控制。

### 6. 多工作区与原生 Git 协作
- [ ] **多本地工作区**：支持创建、切换和隔离多个本地数据工作区（替代单一 `APIX_HOME` 数据目录限制）。
- [ ] **原生 Git 工作区**：支持从远程仓库克隆（GitHub / Gitee / GitLab）或本地初始化 Git 仓库。
- [ ] **可视化 Git 操作**：内置 Commit、Push、Pull、变更状态查看与冲突检测处理，支持用户名密码、Personal Access Token、SSH Key 认证。

### 7. 功能测试编排（Functional Test）
- [ ] **跨集合功能测试套件**：支持将多个请求/集合编排为独立的功能测试配置（类似 `functional_config.json`），可视化查看断言汇总与结果。
- [ ] **无头功能测试 CLI**：支持按功能测试配置文件执行、失败即停（`--bail`）并输出结构化结果报告。

---

## P3 · 性能测试、编辑器与平台支持

### 8. 性能测试 / 压测引擎（JMeter 风格）
- [ ] **压测场景与线程组**：支持固定线程数、递增式（Ramp-up）、阶梯式（Stairs）、尖刺式（Spike）4 种负载模式，支持定时器与变量提取器。
- [ ] **实时监控与压测报告**：实时展示 TPS、响应时间分布（P50/P90/P99 等）、错误率、趋势图表与结果树，支持导出压测报告。
- [ ] **无头压测 CLI**：支持在 CI 或压测机上无界面执行压测计划。
- [ ] **分布式集群压测**：支持 Master / Worker 架构的分布式负载执行与结果汇总。

### 9. 编辑器体验与平台支持
- [ ] **代码编辑器增强**：支持代码折叠、编辑器内查找与替换、文件拖拽上传。
- [ ] **Linux 原生打包**：在发布流程与 CI 中补充 `.deb` / `.rpm` 原生安装包。
