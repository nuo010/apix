package i18n

type GlobalParameters struct {
	Title, Description, BodyHelp, ScopeHelp              string
	DisableInheritance, InheritanceHelp, Saved, Conflict string
	InheritedHelp, InheritedBodyHint                     string
}

var globalParametersZh = GlobalParameters{
	Title:              "全局参数",
	Description:        "统一配置请求参数、请求头和请求体，接口自己的配置优先；支持 {{变量名}}。修改后请保存。",
	BodyHelp:           "JSON 对象只补充缺失的顶层字段，表单只补充缺失的同名字段；格式不同则使用接口请求体。接口无请求体时使用全局请求体，GET、HEAD、OPTIONS 和 WebSocket 不继承请求体。",
	ScopeHelp:          "默认适用于普通 HTTP 请求和 WebSocket 握手。请勿填写仅限某个服务的凭据；已继承全局参数的请求不自动跨域重定向。",
	DisableInheritance: "不继承全局参数",
	InheritanceHelp:    "关闭此接口的全局参数、请求头和请求体继承，不影响文件夹的共享配置。",
	Saved:              "全局参数已保存",
	Conflict:           "全局参数已在其他位置变更，请重新打开此页面后编辑。",
	InheritedHelp:      "来自全局参数",
	InheritedBodyHint:  "该接口会继承全局请求体中缺失的字段（同名以接口为准）。",
}

var globalParametersEn = GlobalParameters{
	Title:              "Global parameters",
	Description:        "Configure shared query parameters, headers and body. Request values take precedence; {{variables}} are supported. Save to apply changes.",
	BodyHelp:           "JSON objects inherit missing top-level fields; forms inherit missing fields. Different body formats use the request body. Requests without a body use the global body, except GET, HEAD, OPTIONS and WebSocket.",
	ScopeHelp:          "Defaults apply to regular HTTP requests and WebSocket handshakes. Avoid service-specific credentials. Requests that inherit defaults do not automatically follow cross-origin redirects.",
	DisableInheritance: "Skip global parameters",
	InheritanceHelp:    "Skip global query parameters, headers and body for this request. Folder defaults are unaffected.",
	Saved:              "Global parameters saved",
	Conflict:           "Global parameters changed elsewhere. Reopen this page before editing.",
	InheritedHelp:      "From global parameters",
	InheritedBodyHint:  "This request inherits missing fields from the global body (request values take precedence).",
}
