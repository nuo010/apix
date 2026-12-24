# Agent instructions for apix

## Project context (read first)

Repo: apix, a local Postman-like API client in Go 1.26 using the Viva GUI framework
(github.com/vivaui/viva v0.6.7, pure Go, self-drawn UI, no WebView). Module path
`github.com/apix/apix`. Read `README.md` before coding. Product version is
`[app] version` in `viva.toml` and `Current` in `internal/update/update.go`;
the public site in `html/` reads `html/update.json`.

Viva source with examples is in the Go module cache:
`$(go env GOMODCACHE)/github.com/vivaui/viva@v0.6.7` (see `examples/guides/*`, `examples/recipes/*`,
and `ui/*.go` doc comments). Read the real API there instead of guessing.

Layout of the running app (`internal/gui`):

- `app.go` owns the window, tabs, and the send pipeline. `Page` paints the titlebar, the left rail (`studio.go`), the sidebar, and the workbench.
- Titlebar (`titlebar.go`, 42 px): brand and the environment selector. Empty space drags the window. New tabs live on the tab bar (`⌘T` / `Ctrl+T`).
- Left rail is 48 px (`RailWidth`). APIs and Settings are always visible. Environments, History, and the load studio are visible by default and can be hidden. Mock and functional tests are hidden by default (experimental) and toggled from Settings or the rail context menu. The theme toggle sits at the bottom of this rail.
- Sidebar (default 248 px) is the collection / folder / request tree, or the environment list. First launch creates a collection named from `Collections.WorkspaceDefaultName` and, when none exists, a default environment.
- Workbench: request tabs, editor, response, and a 40 px right rail with three toggles (request info, code snippets, variables in the request). Wide windows show the inspector inline; narrow windows use drawers.
- Full-width pages replace the sidebar: History, Mock, functional tests, load studio. Settings opens as a centered dialog over the current page.

Send path: `App.Send` builds an `execution.Plan` (inherited auth, scripts, resolved transport options) and runs it off the UI thread with `ui.Effect`. gRPC unary and WebSocket leave that path before the plan runs. HTTP status codes are responses; DNS, timeout, and cancel are errors.

## Release requests

For requests to release or bump the product version, follow the entire [release workflow](README.md#发版流程). Update the app and website versions together, including `html/update.json`, and put all release files in `发版/<version>/`. Verify the artifacts, then commit and push the release source changes. Keep the release directory ignored by Git. Follow the documented manual upload order for R2 and the website.

## Code map

- `internal/model`: plain data types and tree helpers. JSON field names are stable (`SchemaVersion` is 1). No imports outside the standard library.
- `internal/storage`: `Dir`, atomic `ReadJSON` / `WriteJSON`, `NewID`. `APIX_HOME` overrides the data directory.
- `internal/service`: the five interfaces the GUI stores (`Requests`, `History`, `Collections`, `Environments`, `Settings`). `fake` is in-memory for tests. `request` sends HTTP. `store` persists history, collections, environments, and settings.
- `internal/execution`: one send, with no GUI or disk writes. `internal/vars` expands `{{var}}`. `internal/auth` resolves inheritance. `internal/script` is the otto ES5 sandbox.
- `internal/gui`: one feature per file, with that feature's `xxxState` on `App`. `harness_test.go` is the headless `app.Driver` harness (`newHarness`, `click`, `typeInto`, `shows`, `waitFor`, `pump`).
- `internal/i18n`: typed string tables, zh (default) and en. Each feature owns one section file.
- `cmd/apix` wires services and opens the window. `apix-run`, `apix-mock`, `apix-load`, `apix-functional`, and `apix-mcp` are headless entry points over the same packages.

## Visual rules

Colors come from `c.Theme()` and `a.palette` (`internal/gui/theme.go` and `internal/gui/themes`). Light and dark both have to look finished. No RGB literals in feature files.

Lengths use `Space1..Space6` (4/8/12/16/24) and `theme.Metrics`. Method badges go through `a.MethodBadge`; status colors go through `a.palette.StatusColor`.

Icons live in `internal/gui/icons` (Lucide, ISC, compiled with `go tool viva icons`). To add one, download
`https://cdn.jsdelivr.net/npm/lucide-static@0.460.0/icons/<name>.svg` into
`internal/gui/icons/svg/`, then run
`go tool viva icons -o icons.go -pkg icons -license LICENSE-lucide.txt svg`
inside `internal/gui/icons`, and commit the SVG and `icons.go`. `icons.go` is generated; on a merge conflict, regenerate it from the SVGs.

## Rules for feature changes

1. User-visible text goes in the feature's i18n section, as struct fields set in both zh and en. GUI files may hard-code only technical tokens (HTTP method names, "JSON", header names).
2. Keep a feature's UI state in its `xxxState` struct. Never store a `ui.C` or `ui.Box` in a struct. No goroutines, timers, or polling in UI code; async work uses `ui.Effect`. Rows built in loops use `c.Key` / `c.KeyInt`.
3. A new shell hook (a field on `App`, a call from `Page` or `Send`) belongs in `app.go` or `studio.go`. Prefer adding the feature's draw function in its own file.
4. Behavior tests cover what a user depends on. GUI tests use the harness in `internal/gui`, never a real window. Service and library tests use `t.TempDir()`, `t.Setenv("APIX_HOME", ...)`, and `net/http/httptest`. Tests do not reach the public internet.
5. Do not add third-party dependencies unless the task explicitly allows it. Direct dependencies today are Viva and otto.
6. Before finishing, these must pass:
   `gofmt -l .` (empty), `go vet ./...`, `go tool viva vet ./...`, `go test ./... -count=1`.
