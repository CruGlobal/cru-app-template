package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/testkit"
)

// bareApp is an App whose task service has no database: enough to test the
// adapter with handlers written in the test.
func bareApp(t *testing.T) *App {
	t.Helper()
	a, err := New(Deps{
		Config: config.Config{Env: config.Test, SessionSecret: testSecret},
		Log:    testkit.Logger(),
		Tasks:  tasks.New(nil, nil),
		Gate:   NoSignIn{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func serve(a *App, rt Route, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	a.adapt(rt).ServeHTTP(rec, r)
	return rec
}

func TestAdapterErrors(t *testing.T) {
	a := bareApp(t)
	secret := errors.New("password=hunter2 leaked from the database")
	cases := []struct {
		name       string
		kind       Kind
		handler    Handler
		wantStatus int
		wantType   string
		wantBody   string
	}{
		{"http error on a page", KindPage, func(*Ctx) (Response, error) { return Response{}, Error(http.StatusForbidden, "Not allowed") }, 403, "text/html; charset=utf-8", "Not allowed"},
		{"http error on the api", KindAPI, func(*Ctx) (Response, error) { return Response{}, NotFound() }, 404, "application/json", `{"error":"Page not found"}`},
		{"plain error is a 500", KindPage, func(*Ctx) (Response, error) { return Response{}, secret }, 500, "text/html; charset=utf-8", "Something went wrong"},
		{"plain error on the api", KindAPI, func(*Ctx) (Response, error) { return Response{}, secret }, 500, "application/json", `{"error":"Something went wrong"}`},
		{"panic is a 500", KindAction, func(*Ctx) (Response, error) { panic(secret) }, 500, "text/html; charset=utf-8", "Something went wrong"},
		{"empty response is a 500", KindPage, func(*Ctx) (Response, error) { return Response{}, nil }, 500, "text/html; charset=utf-8", "Something went wrong"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(a, Route{Method: "GET", Path: "/x", Kind: tc.kind, Handler: tc.handler}, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x", nil))
			if rec.Code != tc.wantStatus || rec.Header().Get("Content-Type") != tc.wantType {
				t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Content-Type"))
			}
			body := rec.Body.String()
			if !strings.Contains(body, tc.wantBody) {
				t.Fatalf("the body lacks %q:\n%s", tc.wantBody, body)
			}
			if strings.Contains(body, "hunter2") {
				t.Fatalf("the error's detail reached the client:\n%s", body)
			}
		})
	}
}

// TestAdapterSavesSessionOnRedirect is the flash path: a handler sets a
// flash and redirects, and the cookie goes out with the redirect.
func TestAdapterSavesSessionOnRedirect(t *testing.T) {
	a := bareApp(t)
	rt := Route{Method: "POST", Path: "/x", Kind: KindAction, Handler: func(c *Ctx) (Response, error) {
		c.Session.Set("seen", "yes")
		return Redirect("/next"), nil
	}}
	rec := serve(a, rt, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/x", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/next" {
		t.Fatalf("got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != SessionCookie {
		t.Fatalf("cookies: %+v", cookies)
	}
	next := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/next", nil)
	next.AddCookie(cookies[0])
	if got := a.sessions.Load(next).Get("seen"); got != "yes" {
		t.Fatalf("the session did not come back: %q", got)
	}
}

func TestForm(t *testing.T) {
	body := url.Values{"title": {"  hello  "}, "n": {"12"}, "bad": {"1.5"}, "on": {"on"}, "tag": {" a ", "b"}}.Encode()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/x?title=from-query&only_query=1", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := &Ctx{R: r}
	f, err := c.Form()
	if err != nil {
		t.Fatal(err)
	}
	if f.Get("title") != "hello" {
		t.Errorf("title: %q (the body wins and is trimmed)", f.Get("title"))
	}
	if f.Has("only_query") {
		t.Error("a query parameter filled in for a form field")
	}
	if n, ok := f.Int("n"); !ok || n != 12 {
		t.Errorf("n: %d %v", n, ok)
	}
	if _, ok := f.Int("bad"); ok {
		t.Error("1.5 was read as a whole number")
	}
	if _, ok := f.Int("missing"); ok {
		t.Error("a missing field was read as a number")
	}
	if !f.Bool("on") || f.Bool("missing") {
		t.Error("Bool is wrong")
	}
	if got := f.All("tag"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("tag: %q", got)
	}

	big := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/x", strings.NewReader("a="+strings.Repeat("x", maxFormBytes)))
	big.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var he *HTTPError
	if _, err := (&Ctx{R: big}).Form(); !errors.As(err, &he) || he.Status != http.StatusBadRequest {
		t.Errorf("an oversized form: %v, want a 400", err)
	}
}
