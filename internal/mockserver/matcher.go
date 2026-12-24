package mockserver

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/apix/apix/internal/model"
)

type matchResult struct {
	route      Route
	pathParams map[string]string
}

// matchRoutes finds the first enabled route matching r and body.
func matchRoutes(routes []Route, r *http.Request, body []byte) (matchResult, bool) {
	reqPath := cleanPath(r.URL.Path)
	reqQuery := r.URL.Query()
	for _, route := range routes {
		if route.Disabled {
			continue
		}
		if route.Method != "" && route.Method != "*" && !strings.EqualFold(route.Method, r.Method) {
			continue
		}
		pathParams, ok := matchPath(route.Path, reqPath)
		if !ok {
			continue
		}
		if !matchQuery(route.MatchQuery, reqQuery) {
			continue
		}
		if !matchHeaders(route.MatchHeaders, r.Header) {
			continue
		}
		if !matchBody(route.MatchBody, body) {
			continue
		}
		return matchResult{route: route, pathParams: pathParams}, true
	}
	return matchResult{}, false
}

func cleanPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

// matchPath matches a route template like "/api/users/:id" or "/files/*"
// against a request path, returning extracted :param values.
func matchPath(pattern, actual string) (map[string]string, bool) {
	pat := cleanPath(pattern)
	act := cleanPath(actual)
	if pat == act {
		return nil, true
	}
	pSegs := splitSegments(pat)
	aSegs := splitSegments(act)
	var params map[string]string
	for i := 0; i < len(pSegs); i++ {
		ps := pSegs[i]
		if ps == "*" {
			return params, true
		}
		if i >= len(aSegs) {
			return nil, false
		}
		as := aSegs[i]
		if strings.HasPrefix(ps, ":") && len(ps) > 1 {
			if params == nil {
				params = make(map[string]string)
			}
			params[ps[1:]] = as
			continue
		}
		if ps != as {
			return nil, false
		}
	}
	if len(pSegs) != len(aSegs) {
		return nil, false
	}
	return params, true
}

func splitSegments(p string) []string {
	if p == "/" {
		return nil
	}
	return strings.Split(strings.TrimPrefix(p, "/"), "/")
}

func matchQuery(expected []model.KV, actual url.Values) bool {
	for _, kv := range expected {
		if kv.Disabled || kv.Key == "" {
			continue
		}
		vals, ok := actual[kv.Key]
		if !ok {
			return false
		}
		if kv.Value != "" {
			found := false
			for _, v := range vals {
				if v == kv.Value {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}

func matchHeaders(expected []model.KV, actual http.Header) bool {
	for _, kv := range expected {
		if kv.Disabled || kv.Key == "" {
			continue
		}
		vals := actual.Values(kv.Key)
		if len(vals) == 0 {
			return false
		}
		if kv.Value != "" {
			found := false
			for _, v := range vals {
				if v == kv.Value {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}

func matchBody(expected string, actual []byte) bool {
	expected = strings.TrimSpace(expected)
	if expected == "" {
		return true
	}
	var expJSON, actJSON any
	if json.Unmarshal([]byte(expected), &expJSON) == nil && json.Unmarshal(actual, &actJSON) == nil {
		return jsonSubsetMatch(expJSON, actJSON)
	}
	return strings.Contains(string(actual), expected)
}

func jsonSubsetMatch(expected, actual any) bool {
	switch e := expected.(type) {
	case map[string]any:
		a, ok := actual.(map[string]any)
		if !ok {
			return false
		}
		for k, ev := range e {
			av, exists := a[k]
			if !exists || !jsonSubsetMatch(ev, av) {
				return false
			}
		}
		return true
	case []any:
		a, ok := actual.([]any)
		if !ok || len(a) < len(e) {
			return false
		}
		for i := range e {
			if !jsonSubsetMatch(e[i], a[i]) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(expected, actual)
	}
}

// selectExample picks a ResponseExample honoring x-mock-response-id,
// x-mock-response-name, and x-mock-response-code headers.
func selectExample(examples []ResponseExample, headers http.Header) ResponseExample {
	if len(examples) == 0 {
		return ResponseExample{
			StatusCode: http.StatusOK,
			Headers:    []model.KV{{Key: "Content-Type", Value: "application/json"}},
			Body:       `{"mock":true}`,
		}
	}
	if id := strings.TrimSpace(headers.Get(HeaderResponseID)); id != "" {
		for _, ex := range examples {
			if ex.ID == id {
				return normalizeExample(ex)
			}
		}
	}
	if name := strings.TrimSpace(headers.Get(HeaderResponseNam)); name != "" {
		for _, ex := range examples {
			if strings.EqualFold(ex.Name, name) {
				return normalizeExample(ex)
			}
		}
	}
	if codeStr := strings.TrimSpace(headers.Get(HeaderResponseCod)); codeStr != "" {
		if code, err := strconv.Atoi(codeStr); err == nil {
			for _, ex := range examples {
				if ex.StatusCode == code {
					return normalizeExample(ex)
				}
			}
		}
	}
	for _, ex := range examples {
		if ex.Default {
			return normalizeExample(ex)
		}
	}
	return normalizeExample(examples[0])
}

func normalizeExample(ex ResponseExample) ResponseExample {
	if ex.StatusCode <= 0 {
		ex.StatusCode = http.StatusOK
	}
	return ex
}

// routesFromCollections builds fallback routes from linked apix collections.
func routesFromCollections(collections []model.Collection, linkedIDs []string) []Route {
	if len(linkedIDs) == 0 {
		return nil
	}
	wanted := make(map[string]struct{}, len(linkedIDs))
	for _, id := range linkedIDs {
		wanted[id] = struct{}{}
	}
	var routes []Route
	for _, col := range collections {
		if _, ok := wanted[col.ID]; !ok {
			continue
		}
		collectRoutesFromItems(col.Items, &routes)
	}
	return routes
}

func collectRoutesFromItems(items []model.Item, out *[]Route) {
	for _, item := range items {
		if item.Type == model.ItemRequest && item.Request != nil {
			req := item.Request
			if req.Method == model.MethodGRPC {
				continue
			}
			path := extractURLPath(req.URL)
			if path == "" {
				continue
			}
			*out = append(*out, Route{
				ID:     "col-" + req.ID,
				Name:   req.Name,
				Source: SourceCollection,
				Method: string(req.Method),
				Path:   path,
				Examples: []ResponseExample{
					{
						ID:         "default",
						Name:       "Default",
						StatusCode: http.StatusOK,
						Headers:    []model.KV{{Key: "Content-Type", Value: "application/json"}},
						Body:       `{"mock":true,"request":"` + escapeJSONString(req.Name) + `"}`,
						Default:    true,
					},
				},
			})
		}
		if len(item.Items) > 0 {
			collectRoutesFromItems(item.Items, out)
		}
	}
}

func extractURLPath(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	// Handle template prefixes like {{baseUrl}}/api/users
	if strings.HasPrefix(rawURL, "{{") {
		if idx := strings.Index(rawURL, "}}"); idx >= 0 {
			rest := rawURL[idx+2:]
			if q := strings.IndexByte(rest, '?'); q >= 0 {
				rest = rest[:q]
			}
			return cleanPath(rest)
		}
	}
	if u, err := url.Parse(rawURL); err == nil && u.Path != "" {
		return cleanPath(u.Path)
	}
	if q := strings.IndexByte(rawURL, '?'); q >= 0 {
		rawURL = rawURL[:q]
	}
	return cleanPath(rawURL)
}

func escapeJSONString(s string) string {
	b, _ := json.Marshal(s)
	if len(b) >= 2 {
		return string(b[1 : len(b)-1])
	}
	return s
}

// IsCollectionRoute reports a route projected from a linked collection.
func IsCollectionRoute(r Route) bool {
	return r.Source == SourceCollection || strings.HasPrefix(r.ID, "col-")
}

// RoutesFromCollections builds the current routes for the linked collections.
func RoutesFromCollections(collections []model.Collection, linkedIDs []string) []Route {
	return routesFromCollections(collections, linkedIDs)
}

// MergeCollectionRoutes keeps manual routes and overlays saved collection
// responses onto the latest collection paths. Manual routes are not replaced.
func MergeCollectionRoutes(saved, generated []Route) []Route {
	overrides := make(map[string]Route, len(saved))
	manual := make([]Route, 0, len(saved))
	for _, route := range saved {
		if IsCollectionRoute(route) {
			overrides[route.ID] = route
			continue
		}
		manual = append(manual, route)
	}
	out := make([]Route, len(manual), len(manual)+len(generated))
	copy(out, manual)
	for _, route := range generated {
		route.Source = SourceCollection
		if savedRoute, ok := overrides[route.ID]; ok {
			if strings.TrimSpace(savedRoute.Name) != "" {
				route.Name = savedRoute.Name
			}
			if len(savedRoute.Examples) > 0 {
				route.Examples = savedRoute.Examples
			}
			route.Script = savedRoute.Script
			route.Disabled = savedRoute.Disabled
			route.MatchQuery = savedRoute.MatchQuery
			route.MatchHeaders = savedRoute.MatchHeaders
			route.MatchBody = savedRoute.MatchBody
		}
		out = append(out, route)
	}
	return out
}

// ConflictGroupCount is the number of method+path pairs owned by more than one route.
// Different response examples of the same route are not a conflict.
func ConflictGroupCount(routes []Route) int {
	groups := map[string]map[string]struct{}{}
	for _, route := range routes {
		if route.Disabled {
			continue
		}
		key := conflictKey(route)
		owners := groups[key]
		if owners == nil {
			owners = map[string]struct{}{}
			groups[key] = owners
		}
		owners[conflictOwner(route)] = struct{}{}
	}
	count := 0
	for _, owners := range groups {
		if len(owners) > 1 {
			count++
		}
	}
	return count
}

// RouteInConflict reports whether routes[index] shares its method and path with another route.
func RouteInConflict(routes []Route, index int) bool {
	if index < 0 || index >= len(routes) || routes[index].Disabled {
		return false
	}
	key := conflictKey(routes[index])
	owner := conflictOwner(routes[index])
	for i, route := range routes {
		if i == index || route.Disabled {
			continue
		}
		if conflictKey(route) == key && conflictOwner(route) != owner {
			return true
		}
	}
	return false
}

func conflictKey(route Route) string {
	return strings.ToUpper(strings.TrimSpace(route.Method)) + " " + cleanPath(route.Path)
}

func conflictOwner(route Route) string {
	if route.ID != "" {
		return route.ID
	}
	return route.Name + "\n" + route.Method + "\n" + route.Path
}
