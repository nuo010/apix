package mockserver

// CodeExample is an ES5 script the mock editors can insert.
// The sources are the EasyPostman catalog rewritten for otto: no const, let,
// arrows, template strings, or object spread.
type CodeExample struct {
	ID     string
	Source string
}

// CodeExamples are the runnable mock scripts shown next to the editors.
var CodeExamples = []CodeExample{
	{ID: "body", Source: `var input = {};
try { input = JSON.parse(pm.request.body || "{}"); } catch (e) { input = {}; }
var amount = Number(input.amount || 0);
if (amount >= 1000) {
  pm.response.setStatusCode(202);
  pm.response.setBody(JSON.stringify({status: "manual_review", amount: amount}));
} else {
  pm.response.setStatusCode(200);
  pm.response.setBody(JSON.stringify({status: "approved", amount: amount}));
}`},
	{ID: "auth", Source: `var authorization = pm.request.header("Authorization") || "";
if (authorization !== "Bearer demo-token") {
  pm.response.setStatusCode(401);
  pm.response.setHeader("WWW-Authenticate", "Bearer");
  pm.response.setBody(JSON.stringify({error: "invalid_token"}));
} else {
  pm.response.setBody(JSON.stringify({authenticated: true, user: "demo"}));
}`},
	{ID: "echo", Source: `var parsedBody = pm.request.body;
try { parsedBody = JSON.parse(pm.request.body || "null"); } catch (e) {}
pm.response.setBody(JSON.stringify({
  method: pm.request.method,
  path: pm.request.path,
  body: parsedBody,
  traceId: pm.request.header("X-Trace-Id") || null
}));`},
	{ID: "query", Source: `var page = Number(pm.request.query("page") || 1);
if (page < 1) { page = 1; }
var size = Number(pm.request.query("size") || 5);
if (size < 1) { size = 1; }
if (size > 20) { size = 20; }
var items = [];
for (var index = 0; index < size; index++) {
  var id = (page - 1) * size + index + 1;
  items.push({id: id, name: "Item " + id});
}
pm.response.setBody(JSON.stringify({page: page, size: size, total: 100, items: items}));`},
	{ID: "state", Source: `var attempts = Number(pm.state.get("pollAttempts") || 0) + 1;
pm.state.set("pollAttempts", attempts);
var completed = attempts >= 3;
pm.response.setStatusCode(completed ? 200 : 202);
pm.response.setBody(JSON.stringify({
  jobId: "job-1001",
  attempts: attempts,
  status: completed ? "completed" : "processing"
}));`},
	{ID: "delay", Source: `pm.response.setDelayMs(1500);
pm.response.setBody(JSON.stringify({ok: true, message: "delayed"}));`},
	{ID: "path", Source: `var id = pm.request.pathVariable("id") || "";
pm.response.setBody(JSON.stringify({id: id}));`},
}

// ExampleSource returns the ES5 source for a catalog id.
func ExampleSource(id string) (string, bool) {
	for _, example := range CodeExamples {
		if example.ID == id {
			return example.Source, true
		}
	}
	return "", false
}
