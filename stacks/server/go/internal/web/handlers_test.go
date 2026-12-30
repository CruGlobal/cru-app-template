package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"__CRU_GO_MODULE__/internal/model"
	"__CRU_GO_MODULE__/internal/web/webtest"
)

func TestCreateThenComplete(t *testing.T) {
	h := webtest.New(t)

	res := h.PostForm("/tasks", url.Values{"title": {"  Port the routes  "}})
	if res.Status != http.StatusSeeOther {
		t.Fatalf("create: status %d", res.Status)
	}
	taskURL := res.Location()
	page := h.Get(taskURL)
	if !strings.Contains(page.Body, "Task added.") || !strings.Contains(page.Body, "<h1>Port the routes</h1>") {
		t.Fatalf("the task page lacks the flash or the trimmed title:\n%s", page.Body)
	}
	if again := h.Get(taskURL); strings.Contains(again.Body, "Task added.") {
		t.Fatal("the flash was shown twice")
	}

	res = h.PostForm(taskURL+"/complete", url.Values{})
	if res.Status != http.StatusSeeOther || res.Location() != taskURL {
		t.Fatalf("complete: status %d, Location %q", res.Status, res.Location())
	}
	if page = h.Get(taskURL); !strings.Contains(page.Body, "Task marked done.") || strings.Contains(page.Body, "Mark done") {
		t.Fatalf("the done task page is wrong:\n%s", page.Body)
	}

	// A second complete loses cleanly: a message, no second notification.
	res = h.PostForm(taskURL+"/complete", url.Values{})
	if res.Status != http.StatusSeeOther {
		t.Fatalf("second complete: status %d", res.Status)
	}
	if page = h.Get(taskURL); !strings.Contains(page.Body, "already done") {
		t.Fatalf("the second complete did not say the task was already done:\n%s", page.Body)
	}
	// The one real completion queued one job; the worker sends it.
	if ran := h.RunJobs(); ran != 1 {
		t.Fatalf("the worker ran %d jobs, want 1", ran)
	}
	if calls := h.Notifier.Calls(); len(calls) != 1 || calls[0].Title != "Port the routes" {
		t.Fatalf("notifier calls: %+v, want exactly one", calls)
	}
}

func TestBlankTitleIsRefused(t *testing.T) {
	h := webtest.New(t)
	res := h.PostForm("/tasks", url.Values{"title": {"   "}})
	if res.Status != http.StatusSeeOther || res.Location() != "/" {
		t.Fatalf("status %d, Location %q", res.Status, res.Location())
	}
	if page := h.Get("/"); !strings.Contains(page.Body, "A task needs a title.") || !strings.Contains(page.Body, "No tasks yet.") {
		t.Fatalf("home after a blank title:\n%s", page.Body)
	}
}

// TestCrossSitePostIsRefused is the CSRF rule: a POST a browser marks as
// coming from another site never reaches the handler.
func TestCrossSitePostIsRefused(t *testing.T) {
	h := webtest.New(t)
	for _, header := range []http.Header{
		{"Sec-Fetch-Site": {"cross-site"}},
		{"Origin": {"https://evil.example"}},
	} {
		res := h.Do(http.MethodPost, "/tasks", url.Values{"title": {"forged"}}, header)
		if res.Status != http.StatusForbidden {
			t.Errorf("POST with %v: status %d, want 403", header, res.Status)
		}
	}
	list, err := h.Tasks.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("a refused POST created %d tasks", len(list))
	}
}

func TestNotFound(t *testing.T) {
	h := webtest.New(t)
	for _, path := range []string{"/tasks/999", "/tasks/abc", "/tasks/-1", "/nope", "/static/nope.css"} {
		if res := h.Get(path); res.Status != http.StatusNotFound {
			t.Errorf("GET %s: status %d, want 404", path, res.Status)
		}
	}
	if res := h.PostForm("/tasks/999/complete", url.Values{}); res.Status != http.StatusNotFound {
		t.Errorf("complete of a missing task: status %d, want 404", res.Status)
	}
	// A known path with the wrong method is a 404 too.
	if res := h.PostForm("/", url.Values{}); res.Status != http.StatusNotFound {
		t.Errorf("POST /: status %d, want 404", res.Status)
	}
	res := h.Get("/api/nope")
	if res.Status != http.StatusNotFound || res.Header.Get("Content-Type") != "application/json" || !strings.Contains(res.Body, `"error"`) {
		t.Errorf("GET /api/nope: %d %q %s", res.Status, res.Header.Get("Content-Type"), res.Body)
	}
}

func TestUp(t *testing.T) {
	h := webtest.New(t)
	if res := h.Get("/up"); res.Status != http.StatusOK || res.Body != `{"status":"ok"}` {
		t.Fatalf("up: %d %s", res.Status, res.Body)
	}
	if res := h.As("").Get("/up"); res.Status != http.StatusOK || res.Header.Get("Set-Cookie") != "" {
		t.Fatalf("up with no sign-in: %d, Set-Cookie %q", res.Status, res.Header.Get("Set-Cookie"))
	}
	// The liveness probe never touches the database: with the pool closed,
	// pages fail, and /up still answers 200 with the same body.
	h.DB.Pool.Close()
	if res := h.Get("/"); res.Status != http.StatusInternalServerError {
		t.Fatalf("GET / with the pool closed: %d, want 500", res.Status)
	}
	if res := h.Get("/up"); res.Status != http.StatusOK || res.Body != `{"status":"ok"}` {
		t.Fatalf("up with the pool closed: %d %s", res.Status, res.Body)
	}
}

func TestStaticAndSecurityHeaders(t *testing.T) {
	h := webtest.New(t)
	res := h.Get("/static/app.css")
	if res.Status != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/css") {
		t.Fatalf("app.css: %d %q", res.Status, res.Header.Get("Content-Type"))
	}
	home := h.Get("/")
	for name, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Cache-Control":          "no-store",
	} {
		if got := home.Header.Get(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	// The first page ties the session to the signed-in person. After that,
	// a page that does not touch the session sets no cookie.
	if home.Header.Get("Set-Cookie") == "" {
		t.Error("the first page did not set the session cookie")
	}
	if again := h.Get("/"); again.Header.Get("Set-Cookie") != "" {
		t.Error("a page that did not touch the session set a cookie")
	}
}

func TestAPITasks(t *testing.T) {
	h := webtest.New(t)
	open, _ := seed(t, h)
	res := h.Get("/api/tasks")
	if res.Status != http.StatusOK || res.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("status %d, Content-Type %q", res.Status, res.Header.Get("Content-Type"))
	}
	for _, want := range []string{`"title":"` + open.Title + `"`, `"status":"` + string(model.StatusDone) + `"`, `"completed_at":null`} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("the body lacks %s:\n%s", want, res.Body)
		}
	}
}
