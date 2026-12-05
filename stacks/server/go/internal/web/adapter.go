package web

import (
	"errors"
	"net/http"
	"strconv"

	"__CRU_GO_MODULE__/internal/errreport"
	"__CRU_GO_MODULE__/internal/web/views"
)

// Handler is the shape of every route handler: read the request from c,
// return what to answer. It never writes to the ResponseWriter itself.
type Handler func(c *Ctx) (Response, error)

// adapt turns a Route into an http.Handler. For an adapter-style route it
// loads the session, runs the handler, renders the Response into memory,
// saves the session cookie and only then writes. An *HTTPError becomes its
// status; any other error, a panic included, is logged and becomes a 500.
func (a *App) adapt(rt Route) http.Handler {
	if rt.Raw != nil {
		return rt.Raw
	}
	h := rt.Handler
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind := rt.Kind
		if rt.Path == "" {
			kind = kindOf(r.URL.Path)
		}
		c := &Ctx{App: a, R: r, Session: a.sessions.Load(r), Log: a.log}
		if who, ok := IdentityFrom(r.Context()); ok {
			c.User = who
			bindSession(c.Session, who)
		}
		resp, err := a.run(h, c)
		var body []byte
		var contentType string
		if err == nil {
			body, contentType, err = resp.render(r.Context())
		}
		if saveErr := a.sessions.Save(w, c.Session); saveErr != nil && err == nil {
			err = saveErr
		}
		if err != nil {
			a.writeError(w, r, kind, err)
			return
		}
		header := w.Header()
		if resp.location != "" {
			header.Set("Location", resp.location)
		}
		if contentType != "" {
			header.Set("Content-Type", contentType)
			header.Set("Cache-Control", "no-store")
		}
		header.Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(resp.status)
		_, _ = w.Write(body)
	})
}

// run calls the handler and turns a panic into an error.
func (a *App) run(h Handler, c *Ctx) (resp Response, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			if rec == http.ErrAbortHandler { //nolint:errorlint // a sentinel compared by identity, as net/http does
				panic(rec)
			}
			err = errreport.Recovered("panic in handler", rec)
		}
	}()
	if h == nil {
		return Response{}, errors.New("web: route has no handler")
	}
	resp, err = h(c)
	if err == nil && resp.status == 0 {
		return Response{}, errors.New("web: handler returned an empty Response")
	}
	return resp, err
}

// writeError answers an error in the route's shape: JSON for the API, a
// page for everything else. Only an HTTPError's message reaches the client.
func (a *App) writeError(w http.ResponseWriter, r *http.Request, kind Kind, err error) {
	var he *HTTPError
	if !errors.As(err, &he) {
		a.log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "error", err.Error())
		a.report.Error(errreport.WithRequest(r.Context(), r), err)
		he = Error(http.StatusInternalServerError, "Something went wrong")
	}
	var resp Response
	switch kind {
	case KindAPI:
		resp = JSON(he.Status, map[string]string{"error": he.Message})
	case KindPage, KindAction, KindAsset:
		// An error page never takes the flash: it stays for the next real page.
		page := views.ErrorPage{
			Layout:  views.Layout{Title: he.Message, AssetVersion: a.assetVersion},
			Status:  he.Status,
			Message: he.Message,
		}
		resp = Page(views.Error(page))
	}
	body, contentType, renderErr := resp.render(r.Context())
	if renderErr != nil {
		a.log.ErrorContext(r.Context(), "error page failed", "error", renderErr.Error())
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	header := w.Header()
	header.Set("Content-Type", contentType)
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(he.Status)
	_, _ = w.Write(body)
}
