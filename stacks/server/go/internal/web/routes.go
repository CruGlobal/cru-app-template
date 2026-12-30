package web

import (
	"io/fs"
	"net/http"
	"strings"

	"__CRU_GO_MODULE__/api"
)

// Kind says what a route answers with. Tests use it to pick the routes they
// cover, and the adapter uses it to pick the shape of an error.
type Kind int

// The route kinds.
const (
	// KindPage is an HTML page a person opens (GET).
	KindPage Kind = iota + 1
	// KindAction is a form target: it changes something and redirects.
	KindAction
	// KindAPI answers JSON and is described in api/openapi.yaml.
	KindAPI
	// KindAsset is a file: CSS, the OpenAPI document.
	KindAsset
)

// Route is one row of the route table.
type Route struct {
	// Method and Path make the http.ServeMux pattern "METHOD /path/{id}".
	Method string
	Path   string
	Kind   Kind
	// Handler is the adapter-style handler. Raw is a plain http.Handler for
	// the few routes that need one (file servers). Set exactly one.
	Handler Handler
	Raw     http.Handler
	// Public lets a request in with no sign-in. It is false unless a row
	// says otherwise, so a new route is protected without anyone thinking
	// about it. The public routes are pinned in gate_test.go.
	Public bool
}

// Pattern is the http.ServeMux pattern.
func (r Route) Pattern() string { return r.Method + " " + r.Path }

// routeTable is every route the app serves. A new page also needs a row in
// the pages table of pages_test.go; a new API route needs api/openapi.yaml.
func (a *App) routeTable(static fs.FS) []Route {
	return []Route{
		{Method: http.MethodGet, Path: "/{$}", Kind: KindPage, Handler: a.home},
		{Method: http.MethodGet, Path: "/tasks/{id}", Kind: KindPage, Handler: a.taskShow},
		{Method: http.MethodPost, Path: "/tasks", Kind: KindAction, Handler: a.taskCreate},
		{Method: http.MethodPost, Path: "/tasks/{id}/complete", Kind: KindAction, Handler: a.taskComplete},
		{Method: http.MethodGet, Path: "/api/tasks", Kind: KindAPI, Handler: a.apiTasks},
		{Method: http.MethodGet, Path: "/up", Kind: KindAPI, Raw: http.HandlerFunc(serveUp), Public: true},
		{Method: http.MethodGet, Path: "/openapi.yaml", Kind: KindAsset, Raw: http.HandlerFunc(serveOpenAPI)},
		{Method: http.MethodGet, Path: "/static/", Kind: KindAsset, Raw: http.StripPrefix("/static/", http.FileServerFS(static))},
	}
}

// kindOf guesses the error shape for a path no route matched or a request
// refused before routing: JSON under /api/, a page elsewhere.
func kindOf(path string) Kind {
	if strings.HasPrefix(path, "/api/") {
		return KindAPI
	}
	return KindPage
}

func serveOpenAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	_, _ = w.Write(api.Spec)
}
