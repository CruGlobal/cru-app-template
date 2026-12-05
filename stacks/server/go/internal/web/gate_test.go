package web_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/testkit"
	"__CRU_GO_MODULE__/internal/web"
	"__CRU_GO_MODULE__/internal/web/webtest"
)

// TestPublicRoutes pins the routes that answer without sign-in. Marking a
// route Public is a decision: it shows up here as a failing test, and the
// list below is changed on purpose or not at all.
func TestPublicRoutes(t *testing.T) {
	h := webtest.New(t)
	var public []string
	for _, rt := range h.App.Routes() {
		if rt.Public {
			public = append(public, rt.Pattern())
		}
	}
	if want := []string{"GET /up"}; !slices.Equal(public, want) {
		t.Fatalf("public routes are %q, want %q", public, want)
	}
	// The health route really answers a stranger.
	if res := h.As("").Get("/up"); res.Status != http.StatusOK {
		t.Fatalf("GET /up with no sign-in: %d", res.Status)
	}
}

// TestEveryOtherRouteNeedsSignIn asks for every route that is not public
// with a request the Gate refuses, and for a path no route names. Each must
// answer 401 in the route's own shape, and no handler may run.
func TestEveryOtherRouteNeedsSignIn(t *testing.T) {
	h := webtest.New(t)
	open, _ := seed(t, h)
	stranger := h.As("")
	sample := strings.NewReplacer("{id}", "1", "{$}", "")

	check := func(method, path string, kind web.Kind) {
		t.Helper()
		var res webtest.Result
		if method == http.MethodPost {
			res = stranger.PostForm(path, url.Values{"title": {"from a stranger"}})
		} else {
			res = stranger.Do(method, path, nil, nil)
		}
		if res.Status != http.StatusUnauthorized {
			t.Errorf("%s %s with no sign-in: status %d, want 401", method, path, res.Status)
			return
		}
		if !strings.Contains(res.Body, "Sign-in required") {
			t.Errorf("%s %s: the 401 does not say sign-in is required:\n%s", method, path, res.Body)
		}
		wantType := "text/html; charset=utf-8"
		if kind == web.KindAPI {
			wantType = "application/json"
		}
		if got := res.Header.Get("Content-Type"); got != wantType {
			t.Errorf("%s %s: Content-Type %q, want %q", method, path, got, wantType)
		}
		if res.Header.Get("Set-Cookie") != "" {
			t.Errorf("%s %s: a refused request got a session cookie", method, path)
		}
	}
	protected := 0
	for _, rt := range h.App.Routes() {
		if rt.Public {
			continue
		}
		protected++
		check(rt.Method, sample.Replace(rt.Path), rt.Kind)
	}
	if protected == 0 {
		t.Fatal("no protected route was checked")
	}
	// A path the table does not name tells a stranger nothing either.
	check(http.MethodGet, "/no-such-page", web.KindPage)
	check(http.MethodGet, "/api/no-such-thing", web.KindAPI)

	// Nothing a stranger posted got through.
	list, err := h.Tasks.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("there are %d tasks, want the 2 that were seeded", len(list))
	}
	if got, err := h.Tasks.Get(t.Context(), open.ID); err != nil || got.CompletedAt != nil {
		t.Fatalf("a stranger completed a task: %+v %v", got, err)
	}
}

// TestNoSignInLetsEveryoneIn: under NoSignIn every route answers a request
// nobody signed, and the page names nobody.
func TestNoSignInLetsEveryoneIn(t *testing.T) {
	h := webtest.New(t, func(d *web.Deps) { d.Gate = web.NoSignIn{} })
	stranger := h.As("")
	page := stranger.Get("/")
	if page.Status != http.StatusOK || strings.Contains(page.Body, `<span class="user">`) {
		t.Fatalf("GET / under NoSignIn: %d\n%s", page.Status, page.Body)
	}
	if res := stranger.PostForm("/tasks", url.Values{"title": {"from anyone"}}); res.Status != http.StatusSeeOther {
		t.Fatalf("POST /tasks under NoSignIn: %d", res.Status)
	}
}

// TestNewNeedsAGate: there is no default Gate, so an app cannot be built
// open by leaving it out.
func TestNewNeedsAGate(t *testing.T) {
	h := webtest.New(t)
	if _, err := web.New(web.Deps{Config: config.Config{Env: config.Test, SessionSecret: "test-secret-test-secret-test-secret-0000"}, Log: testkit.Logger(), Tasks: h.Tasks}); err == nil {
		t.Fatal("web.New built an app with no Gate")
	}
}

// The signed-in email reaches the handler and the page.
func TestPageShowsWhoIsSignedIn(t *testing.T) {
	h := webtest.New(t)
	if res := h.Get("/"); !strings.Contains(res.Body, `<span class="user">`+webtest.DefaultUser+`</span>`) {
		t.Fatalf("the page does not show the signed-in email:\n%s", res.Body)
	}
	other := h.As("Sam@Example.com")
	if res := other.Get("/"); !strings.Contains(res.Body, `<span class="user">sam@example.com</span>`) {
		t.Fatalf("the page does not show the second person (lower case):\n%s", res.Body)
	}
}

// TestSessionIsNotCarriedBetweenPeople: who a request is from comes from
// the Gate on that request, never from the cookie. When the same browser comes
// back signed in as someone else, the first person's session is gone.
func TestSessionIsNotCarriedBetweenPeople(t *testing.T) {
	h := webtest.New(t)
	// Pat gets a flash message that waits in the session.
	if res := h.PostForm("/tasks", url.Values{"title": {" "}}); res.Status != http.StatusSeeOther {
		t.Fatalf("status %d", res.Status)
	}
	// Same browser, same cookies, now signed in as Sam.
	h.User = "sam@example.com"
	page := h.Get("/")
	if strings.Contains(page.Body, "A task needs a title.") {
		t.Fatal("Sam was shown the message left in Pat's session")
	}
	if !strings.Contains(page.Body, "sam@example.com") || strings.Contains(page.Body, webtest.DefaultUser) {
		t.Fatalf("the page is not Sam's:\n%s", page.Body)
	}
	// And the message did not come back for Pat either: the session ended.
	h.User = webtest.DefaultUser
	if page := h.Get("/"); strings.Contains(page.Body, "A task needs a title.") {
		t.Fatal("the old session came back")
	}
}
