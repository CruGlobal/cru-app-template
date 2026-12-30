package errreport

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/rollbar/rollbar-go"
)

// sendTimeout limits each send. The SDK's default HTTP client never times
// out.
const sendTimeout = 5 * time.Second

// closeLimit is the longest Close waits for queued reports. serve stops
// within shutdownGrace (8 seconds) and Cloud Run kills the container 10
// seconds after SIGTERM, so this fits in what is left.
const closeLimit = 2 * time.Second

// errorStackSkip is how many frames of this package and of the SDK sit
// between the caller of Error and the SDK's own stack capture. A test pins
// it: the first frame of a report is the caller of Error.
const errorStackSkip = 4

// newTransport is the SDK's queued transport with a time limit on each send.
// It is the only place an HTTP client is built.
func newTransport(s Settings) rollbar.Transport {
	t := rollbar.NewAsyncTransport(s.Token, s.Endpoint, rollbar.DefaultBuffer)
	t.SetHTTPClient(&http.Client{Timeout: sendTimeout})
	return t
}

// build is New with the transport factory as a parameter, so a test can see
// that nothing is built without settings, and can capture what would be
// sent without sending it.
func build(s Settings, transport func(Settings) rollbar.Transport) Reporter {
	// No token or no endpoint (a laptop, tests, CI, or an app whose
	// Terraform leaves Flightdeck off): nothing is built and nothing is sent.
	// The SDK's default endpoint is rollbar.com, where nobody would see the
	// errors, so the endpoint is required too.
	if !s.Enabled() {
		return Noop{}
	}
	// NewSync builds no HTTP client and starts nothing; the transport from
	// the factory replaces its own.
	c := rollbar.NewSync(s.Token, s.Environment, s.CodeVersion, "", "")
	c.Transport = transport(s)
	c.SetEndpoint(s.Endpoint)
	// A failed send would print the whole report to stderr; the app's own
	// log line already says what failed.
	c.SetPrintPayloadOnError(false)
	return &rollbarReporter{client: c}
}

// rollbarReporter is the Reporter that sends to Flightdeck.
type rollbarReporter struct {
	client *rollbar.Client
	// mu keeps a report from racing Close: the SDK's queue panics when
	// written to after it is closed.
	mu     sync.RWMutex
	closed bool
}

func (r *rollbarReporter) Error(ctx context.Context, err error) {
	if err == nil {
		return
	}
	r.send(ctx, rollbar.ERR, err, errorStackSkip)
}

func (r *rollbarReporter) Panic(ctx context.Context, value any) {
	// The stack of a PanicError is the panic's, so the skip does not matter.
	r.send(ctx, rollbar.CRIT, newPanicError("panic", value, 1), 0)
}

func (r *rollbarReporter) send(ctx context.Context, level string, err error, skip int) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return
	}
	var extras map[string]any
	if job, ok := JobFrom(ctx); ok {
		extras = map[string]any{"job_kind": job.Kind, "job_id": job.ID, "job_attempts": job.Attempts}
	}
	if req, ok := RequestFrom(ctx); ok {
		// The SDK reads the URL, the method, the headers, the query and
		// the parsed form. This request has only the first three.
		hr := &http.Request{Method: req.Method, URL: &url.URL{Path: req.Path}, Header: req.Header}
		r.client.RequestErrorWithStackSkipWithExtrasAndContext(ctx, level, hr, err, skip, extras)
		return
	}
	r.client.ErrorWithStackSkipWithExtrasAndContext(ctx, level, err, skip, extras)
}

func (r *rollbarReporter) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	r.mu.Unlock()
	done := make(chan struct{})
	go func() {
		_ = r.client.Close() // the queued transport's Close never fails
		close(done)
	}()
	timer := time.NewTimer(closeLimit)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}
