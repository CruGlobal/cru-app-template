// Package web is the HTTP layer: a thin adapter over net/http, with no
// framework. A request flows like this:
//
//  1. access log and panic recovery (middleware.go);
//  2. security headers;
//  3. CSRF: http.CrossOriginProtection refuses cross-site POSTs by their
//     Sec-Fetch-Site or Origin header, so forms carry no token;
//  4. http.ServeMux matches "METHOD /path/{id}" patterns from the route
//     table in routes.go;
//  5. the sign-in gate (gate.go) asks Deps.Gate who sent the request, on
//     every route the table does not mark Public, and answers 401 when the
//     Gate refuses;
//  6. the adapter (adapter.go) loads the session, runs the handler, renders
//     what it returned and saves the session.
//
// Handlers return (Response, error) and never write to the ResponseWriter.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/errreport"
	"__CRU_GO_MODULE__/internal/tasks"
)

//go:embed static
var staticFiles embed.FS

// Deps is everything the web layer talks to.
type Deps struct {
	Config config.Config
	Log    *slog.Logger
	Tasks  *tasks.Service
	// Gate says who sent a request (gate.go). There is no default: an app
	// with no sign-in passes NoSignIn{} on purpose.
	Gate Gate
	// Flags is the feature flags (flags.go in a new app; flags_none.go in a
	// port, which has none).
	Flags Flags
	// Report gets every 500 and every panic (internal/errreport). Nil
	// reports nothing.
	Report errreport.Reporter
}

// App is the HTTP application. Build it with New; it is an http.Handler.
type App struct {
	log          *slog.Logger
	tasks        *tasks.Service
	gate         Gate
	flags        Flags
	report       errreport.Reporter
	sessions     *SessionCodec
	routes       []Route
	handler      http.Handler
	assetVersion string
}

// New builds the App and registers every route.
func New(d Deps) (*App, error) {
	if d.Log == nil || d.Tasks == nil || d.Gate == nil {
		return nil, errors.New("web: Deps needs Log, Tasks and Gate")
	}
	sessions, err := NewSessionCodec(d.Config.SessionSecret, d.Config.IsProduction())
	if err != nil {
		return nil, err
	}
	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}
	css, err := fs.ReadFile(static, "app.css")
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(css)
	a := &App{log: d.Log, tasks: d.Tasks, gate: d.Gate, flags: d.Flags, report: d.Report, sessions: sessions, assetVersion: hex.EncodeToString(sum[:])[:12]}
	if a.report == nil {
		a.report = errreport.Noop{}
	}
	a.routes = a.routeTable(static)

	mux := http.NewServeMux()
	for _, rt := range a.routes {
		mux.Handle(rt.Pattern(), a.requireSignIn(rt, a.adapt(rt)))
	}
	// Everything the table does not name is a 404 page (a known path with
	// the wrong method included). It is behind the sign-in gate too, so a
	// stranger cannot tell which paths exist.
	notFound := Route{Kind: KindPage, Handler: func(*Ctx) (Response, error) { return Response{}, NotFound() }}
	mux.Handle("/", a.requireSignIn(notFound, a.adapt(notFound)))

	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.log.WarnContext(r.Context(), "cross-origin request refused", "method", r.Method, "path", r.URL.Path)
		a.writeError(w, r, kindOf(r.URL.Path), Error(http.StatusForbidden, "Cross-origin request refused"))
	}))
	a.handler = a.logAndRecover(securityHeaders(csrf.Handler(mux)))
	return a, nil
}

// ServeHTTP implements http.Handler.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.handler.ServeHTTP(w, r) }

// Routes returns the route table. Tests use it: the render-every-page test
// to see that no page is left out, the link crawler to check form targets,
// and the contract test to compare it with api/openapi.yaml.
func (a *App) Routes() []Route { return append([]Route(nil), a.routes...) }
