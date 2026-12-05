package errreport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rollbar/rollbar-go"
)

// fakeTransport stands in for the SDK's network transport: it keeps each
// report it is given and sends nothing.
type fakeTransport struct {
	mu     sync.Mutex
	bodies []map[string]any
	closes int
	// block, when set, makes Close wait until it is closed.
	block chan struct{}
}

func (f *fakeTransport) Send(body map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bodies = append(f.bodies, body)
	return nil
}

func (f *fakeTransport) Close() error {
	f.mu.Lock()
	f.closes++
	f.mu.Unlock()
	if f.block != nil {
		<-f.block
	}
	return nil
}

func (f *fakeTransport) sent() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.bodies...)
}

func (f *fakeTransport) Wait()                                        {}
func (f *fakeTransport) SetToken(string)                              {}
func (f *fakeTransport) SetEndpoint(string)                           {}
func (f *fakeTransport) SetLogger(rollbar.ClientLogger)               {}
func (f *fakeTransport) SetRetryAttempts(int)                         {}
func (f *fakeTransport) SetPrintPayloadOnError(bool)                  {}
func (f *fakeTransport) SetHTTPClient(*http.Client)                   {}
func (f *fakeTransport) SetItemsPerMinute(int)                        {}
func (f *fakeTransport) SetContext(context.Context)                   {}
func (f *fakeTransport) SetErrorLevelFilters(map[reflect.Type]string) {}
func (f *fakeTransport) IsMessageFiltered(any, string) bool           { return false }
func (f *fakeTransport) SetLoggerLevel(string)                        {}

var settings = Settings{Token: "test-token", Endpoint: "http://127.0.0.1:9/api/1/item/", Environment: "staging", CodeVersion: "abc123"}

// withFake builds the Rollbar reporter on a fake transport.
func withFake(t *testing.T) (*rollbarReporter, *fakeTransport) {
	t.Helper()
	fake := &fakeTransport{}
	r, ok := build(settings, func(Settings) rollbar.Transport { return fake }).(*rollbarReporter)
	if !ok {
		t.Fatal("build with full settings did not return the Rollbar reporter")
	}
	return r, fake
}

// TestNoSettingsBuildsNothing is the fail-closed rule: without both the
// token and the endpoint, no transport and so no HTTP client is built, and
// the reporter is the no-op.
func TestNoSettingsBuildsNothing(t *testing.T) {
	for _, s := range []Settings{
		{},
		{Endpoint: settings.Endpoint, Environment: "staging", CodeVersion: "abc123"},
		{Token: settings.Token, Environment: "staging", CodeVersion: "abc123"},
	} {
		got := build(s, func(Settings) rollbar.Transport {
			t.Fatalf("a transport was built for %+v", s)
			return nil
		})
		if _, ok := got.(Noop); !ok {
			t.Errorf("build(%+v) = %T, want Noop", s, got)
		}
		if s.Enabled() {
			t.Errorf("%+v says it is enabled", s)
		}
	}
	if _, ok := New(Settings{}).(Noop); !ok {
		t.Error("New with no settings is not Noop")
	}
	// Noop takes every call quietly.
	n := Noop{}
	n.Error(t.Context(), errors.New("x"))
	n.Panic(t.Context(), "x")
	n.Close()
}

func TestErrorReport(t *testing.T) {
	r, fake := withFake(t)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/tasks/7/complete?token=query-secret", strings.NewReader("note=body-secret"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "browser/1.0")
	req.Header.Set("Authorization", "Bearer header-secret")
	req.Header.Set("Cookie", "session=cookie-secret")
	req.Header.Set("X-Goog-Iap-Jwt-Assertion", "iap-secret")
	req.Header.Set("X-Api-Key", "key-secret")
	if err := req.ParseForm(); err != nil {
		t.Fatal(err)
	}

	r.Error(WithRequest(t.Context(), req), errors.New("the database is down"))
	r.Error(t.Context(), nil)

	bodies := fake.sent()
	if len(bodies) != 1 {
		t.Fatalf("sent %d reports, want 1", len(bodies))
	}
	raw, err := json.Marshal(bodies[0])
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, secret := range []string{"query-secret", "body-secret", "header-secret", "cookie-secret", "iap-secret", "key-secret"} {
		if strings.Contains(text, secret) {
			t.Errorf("the report holds %q:\n%s", secret, text)
		}
	}

	var body struct {
		Data struct {
			Environment string `json:"environment"`
			CodeVersion string `json:"code_version"`
			Level       string `json:"level"`
			Title       string `json:"title"`
			Request     struct {
				URL     string            `json:"url"`
				Method  string            `json:"method"`
				Headers map[string]string `json:"headers"`
				Query   string            `json:"query_string"`
				Post    map[string]any    `json:"POST"`
			} `json:"request"`
			Body struct {
				TraceChain []struct {
					Frames []struct {
						Method string `json:"method"`
					} `json:"frames"`
				} `json:"trace_chain"`
			} `json:"body"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	d := body.Data
	if d.Environment != "staging" || d.CodeVersion != "abc123" || d.Level != "error" || d.Title != "the database is down" {
		t.Errorf("environment %q, code version %q, level %q, title %q", d.Environment, d.CodeVersion, d.Level, d.Title)
	}
	if d.Request.URL != "/tasks/7/complete" || d.Request.Method != http.MethodPost || d.Request.Query != "" || len(d.Request.Post) != 0 {
		t.Errorf("request: %+v", d.Request)
	}
	wantHeaders := map[string]string{"Content-Type": "application/x-www-form-urlencoded", "User-Agent": "browser/1.0"}
	if !reflect.DeepEqual(d.Request.Headers, wantHeaders) {
		t.Errorf("headers %v, want %v", d.Request.Headers, wantHeaders)
	}
	// errorStackSkip is right: the stack starts at the caller of Error.
	if len(d.Body.TraceChain) == 0 || len(d.Body.TraceChain[0].Frames) == 0 ||
		!strings.HasSuffix(d.Body.TraceChain[0].Frames[0].Method, "TestErrorReport") {
		t.Errorf("the stack does not start at the caller of Error: %+v", d.Body.TraceChain)
	}
}

func TestJobReport(t *testing.T) {
	r, fake := withFake(t)
	r.Error(WithJob(t.Context(), Job{Kind: "tasks.completed", ID: 42, Attempts: 3}), errors.New("send failed"))
	bodies := fake.sent()
	if len(bodies) != 1 {
		t.Fatalf("sent %d reports, want 1", len(bodies))
	}
	data, _ := bodies[0]["data"].(map[string]any)
	custom, _ := data["custom"].(map[string]any)
	if custom["job_kind"] != "tasks.completed" || custom["job_id"] != int64(42) || custom["job_attempts"] != 3 {
		t.Errorf("custom: %v", custom)
	}
	if _, ok := data["request"]; ok {
		t.Error("a job report carries a request")
	}
}

func panicsHere() { panic("nil map") }

func TestPanicReport(t *testing.T) {
	r, fake := withFake(t)
	func() {
		defer func() { r.Panic(t.Context(), recover()) }()
		panicsHere()
	}()
	bodies := fake.sent()
	if len(bodies) != 1 {
		t.Fatalf("sent %d reports, want 1", len(bodies))
	}
	raw, err := json.Marshal(bodies[0])
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{`"level":"critical"`, `"title":"panic: nil map"`, "panicsHere"} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %s:\n%s", want, text)
		}
	}
}

func TestClose(t *testing.T) {
	r, fake := withFake(t)
	r.Close()
	r.Close()
	if fake.closes != 1 {
		t.Errorf("the transport was closed %d times, want 1", fake.closes)
	}
	r.Error(t.Context(), errors.New("after close"))
	r.Panic(t.Context(), "after close")
	if n := len(fake.sent()); n != 0 {
		t.Errorf("%d reports sent after Close", n)
	}

	// Close never waits on a stuck send for longer than closeLimit.
	stuck, blocked := withFake(t)
	blocked.block = make(chan struct{})
	defer close(blocked.block)
	start := time.Now()
	stuck.Close()
	if took := time.Since(start); took < closeLimit || took > closeLimit+time.Second {
		t.Errorf("Close on a stuck transport took %s, want about %s", took, closeLimit)
	}
}

func TestDropHeader(t *testing.T) {
	for _, name := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Set-Cookie", "X-Goog-Iap-Jwt-Assertion", "X-Goog-Authenticated-User-Email", "X-Api-Key", "X-Csrf-Token", "X-Hub-Signature-256"} {
		if !dropHeader(name) {
			t.Errorf("%s is kept", name)
		}
	}
	for _, name := range []string{"User-Agent", "Accept", "Content-Type", "Referer", "Sec-Fetch-Site", "X-Cloud-Trace-Context"} {
		if dropHeader(name) {
			t.Errorf("%s is dropped", name)
		}
	}
}

func TestRecovered(t *testing.T) {
	cause := errors.New("boom")
	var err error
	func() {
		defer func() { err = Recovered("panic in handler", recover()) }()
		panic(cause)
	}()
	if err.Error() != "panic in handler: boom" || !errors.Is(err, cause) {
		t.Fatalf("got %v", err)
	}
	var pe *PanicError
	if !errors.As(err, &pe) || len(pe.Stack()) == 0 || !strings.HasSuffix(pe.Stack()[0].Function, "TestRecovered.func1.1") {
		t.Fatalf("the stack does not start in the recovering function: %+v", pe)
	}
	if errors.Unwrap(Recovered("x", "a string")) != nil {
		t.Error("a non-error panic value unwraps to something")
	}
}
