// Package webtest runs the real App for tests: a fresh database, the fakes
// for outside systems, a real HTTP server and a browser-like client (cookie jar, no automatic
// redirects). Requests are signed in through a fake Gate (see Harness.User).
// It also holds the link crawler.
package webtest

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/notify/notifyfake"
	"__CRU_GO_MODULE__/internal/queue"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/testkit"
	"__CRU_GO_MODULE__/internal/web"
)

// Harness is one test's running app.
type Harness struct {
	T     *testing.T
	App   *web.App
	DB    *testkit.DB
	Tasks *tasks.Service
	// User is the email every request is signed in as (DefaultUser at
	// first). Set it to "" to send a request nobody signed in, or use As.
	User string
	// URL is the test server's base URL, without a trailing slash.
	URL    string
	client *http.Client

	// Notifier is the fake outside system the app's jobs call.
	Notifier *notifyfake.Fake
	// Worker is a queue worker with the app's job handlers. Nothing runs it
	// in the background: call RunJobs.
	Worker *queue.Worker
}

// userHeader carries Harness.User to the fake Gate. Only the harness's own
// client sends it, and only the fake Gate reads it.
const userHeader = "X-Webtest-User"

// errNotSignedIn is the fake Gate's refusal.
var errNotSignedIn = errors.New("webtest: no user")

// gate is the fake Gate: the request is from whoever the harness says.
type gate struct{}

func (gate) Who(r *http.Request) (web.Identity, error) {
	email := r.Header.Get(userHeader)
	if email == "" {
		return web.Identity{}, errNotSignedIn
	}
	return web.Identity{Email: strings.ToLower(email)}, nil
}

// DefaultUser is who a new Harness is signed in as.
const DefaultUser = "pat@example.com"

// Result is one answer, with the body already read.
type Result struct {
	Status int
	Header http.Header
	Body   string
}

// Location is the Location header's path and query (the host is dropped).
func (r Result) Location() string {
	u, err := url.Parse(r.Header.Get("Location"))
	if err != nil {
		return ""
	}
	return u.RequestURI()
}

// New starts the real app on a fresh migrated database. Each option may
// change the Deps before the app is built, for example to swap the Gate.
func New(t *testing.T, options ...func(*web.Deps)) *Harness {
	t.Helper()
	d := testkit.NewDB(t)
	log := testkit.Logger()
	notifier := &notifyfake.Fake{}
	svc := tasks.New(d.Pool, notifier)
	// The worker never waits between tries, so a test can step a retry.
	worker := queue.NewWorker(d.Pool, log, queue.Options{Backoff: func(int) time.Duration { return 0 }})
	svc.Register(worker)
	deps := web.Deps{
		Config: config.Config{Env: config.Test, SessionSecret: "test-secret-test-secret-test-secret-0000"},
		Log:    log,
		Tasks:  svc,
		Gate:   gate{},
	}
	for _, option := range options {
		option(&deps)
	}
	app, err := web.New(deps)
	if err != nil {
		t.Fatalf("webtest: build app: %v", err)
	}
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	h := &Harness{T: t, App: app, DB: d, Tasks: svc, User: DefaultUser, URL: srv.URL, Notifier: notifier, Worker: worker}
	h.client = newClient(t, srv.Client().Transport)
	return h
}

// newClient is a browser-like client: its own cookie jar, and redirects are
// returned, not followed.
func newClient(t *testing.T, transport http.RoundTripper) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("webtest: cookie jar: %v", err)
	}
	return &http.Client{
		Transport:     transport,
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// As returns a second browser on the same app: its own cookies, signed in
// as email. As("") is a browser with no sign-in at all.
func (h *Harness) As(email string) *Harness {
	h.T.Helper()
	other := *h
	other.User = email
	other.client = newClient(h.T, h.client.Transport)
	return &other
}

// RunJobs runs every queued job that is ready, as the worker process would,
// and returns how many it ran.
func (h *Harness) RunJobs() int {
	h.T.Helper()
	n, err := h.Worker.Drain(h.T.Context())
	if err != nil {
		h.T.Fatalf("webtest: run jobs: %v", err)
	}
	return n
}

// Get requests a path the way a browser navigation does.
func (h *Harness) Get(path string) Result {
	h.T.Helper()
	return h.Do(http.MethodGet, path, nil, nil)
}

// PostForm posts a form the way a browser does from the app's own page
// (Sec-Fetch-Site: same-origin).
func (h *Harness) PostForm(path string, form url.Values) Result {
	h.T.Helper()
	return h.Do(http.MethodPost, path, form, http.Header{"Sec-Fetch-Site": {"same-origin"}})
}

// Do sends one request. A non-nil form is sent as a urlencoded body. The
// request is signed in as h.User, unless h.User is "".
func (h *Harness) Do(method, path string, form url.Values, header http.Header) Result {
	h.T.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(context.Background(), method, h.URL+path, body)
	if err != nil {
		h.T.Fatalf("webtest: %s %s: %v", method, path, err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if h.User != "" {
		req.Header.Set(userHeader, h.User)
	}
	for k, vs := range header {
		req.Header.Del(k)
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := h.client.Do(req)
	if err != nil {
		h.T.Fatalf("webtest: %s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		h.T.Fatalf("webtest: read %s %s: %v", method, path, err)
	}
	return Result{Status: resp.StatusCode, Header: resp.Header, Body: string(raw)}
}
