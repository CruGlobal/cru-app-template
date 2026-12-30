// Package errreport sends the app's errors to Flightdeck, which speaks
// Rollbar's protocol, through the official Rollbar SDK. It is the only
// package that imports the SDK (.golangci.yml's depguard rule says so).
//
// The settings come from the environment, read by internal/config:
// ROLLBAR_ACCESS_TOKEN, ROLLBAR_ENDPOINT, ENVIRONMENT and GIT_SHA. The
// endpoint is never written in the app: the app's Terraform module sets
// ROLLBAR_ENDPOINT to Flightdeck, so the same image reports to the right
// place wherever it runs.
//
// The web layer reports every 500 and every panic. The queue worker reports
// a job that failed for good, or panicked, with Error(WithJob(ctx, job),
// err), and wraps a recovered panic with Recovered so the report carries
// the panic's stack.
package errreport

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strings"
)

// Reporter sends errors to Flightdeck. Every method is safe to call from
// many goroutines, and never blocks on the network except Close.
type Reporter interface {
	// Error reports err. A request or job attached to ctx (WithRequest,
	// WithJob) goes with it. A nil err is ignored.
	Error(ctx context.Context, err error)
	// Panic reports a value recover() returned, with the stack of the
	// panic. Call it from the deferred function that recovered.
	Panic(ctx context.Context, value any)
	// Close sends what is still queued, waiting at most a few seconds, and
	// then drops any later report. Call it once before the process exits.
	Close()
}

// Settings is what New needs. internal/config fills it from the environment.
type Settings struct {
	// Token is ROLLBAR_ACCESS_TOKEN, the server token. Never log it.
	Token string
	// Endpoint is ROLLBAR_ENDPOINT, where reports go (Flightdeck).
	Endpoint string
	// Environment is ENVIRONMENT (staging or production), sent with each
	// report.
	Environment string
	// CodeVersion is GIT_SHA, the commit the image was built from, sent as
	// the code version.
	CodeVersion string
}

// Enabled reports whether reports would be sent: the token and the endpoint
// are both set.
func (s Settings) Enabled() bool { return s.Token != "" && s.Endpoint != "" }

// New returns the Rollbar reporter, or Noop when the token or the endpoint
// is not set.
func New(s Settings) Reporter { return build(s, newTransport) }

// Noop reports nothing. New returns it when the settings are absent, as they
// are locally, in tests, in CI, and in an app whose Terraform leaves
// Flightdeck error reporting off.
type Noop struct{}

// Error does nothing.
func (Noop) Error(context.Context, error) {}

// Panic does nothing.
func (Noop) Panic(context.Context, any) {}

// Close does nothing.
func (Noop) Close() {}

// Request is the part of an HTTP request a report carries: the method, the
// path and the headers that cannot hold a credential. It never holds the
// body, the query string or a cookie.
type Request struct {
	Method string
	Path   string
	Header http.Header
}

type requestKey struct{}

// WithRequest attaches r to ctx for a report. Only the method, the path and
// the headers dropHeader lets through are kept.
func WithRequest(ctx context.Context, r *http.Request) context.Context {
	req := Request{Method: r.Method, Header: http.Header{}}
	if r.URL != nil {
		req.Path = r.URL.Path
	}
	for name, values := range r.Header {
		if !dropHeader(name) {
			req.Header[name] = append([]string(nil), values...)
		}
	}
	return context.WithValue(ctx, requestKey{}, req)
}

// RequestFrom returns the request WithRequest attached to ctx.
func RequestFrom(ctx context.Context) (Request, bool) {
	req, ok := ctx.Value(requestKey{}).(Request)
	return req, ok
}

// Job names a queue job a report is about.
type Job struct {
	Kind     string
	ID       int64
	Attempts int
}

type jobKey struct{}

// WithJob attaches job to ctx for a report.
func WithJob(ctx context.Context, job Job) context.Context {
	return context.WithValue(ctx, jobKey{}, job)
}

// JobFrom returns the job WithJob attached to ctx.
func JobFrom(ctx context.Context) (Job, bool) {
	job, ok := ctx.Value(jobKey{}).(Job)
	return job, ok
}

// dropHeader reports whether a request header may carry a credential or a
// session, so a report must leave it out: Authorization, Cookie, IAP's
// X-Goog-Iap-Jwt-Assertion and anything named like them.
func dropHeader(name string) bool {
	n := strings.ToLower(name)
	for _, part := range []string{"auth", "cookie", "token", "secret", "key", "assertion", "signature", "session", "password"} {
		if strings.Contains(n, part) {
			return true
		}
	}
	return false
}

// PanicError is a recovered panic as an error. It keeps the stack of the
// panic, which the Rollbar SDK reads through Stack.
type PanicError struct {
	// Value is what recover() returned.
	Value  any
	prefix string
	frames []runtime.Frame
}

// Recovered turns a value recover() returned into an error whose text is
// "<prefix>: <value>" and whose stack is the panic's. Call it from the
// deferred function that recovered.
func Recovered(prefix string, value any) error { return newPanicError(prefix, value, 1) }

// newPanicError captures the stack above skip frames of its own callers.
func newPanicError(prefix string, value any, skip int) *PanicError {
	pc := make([]uintptr, 64)
	n := runtime.Callers(2+skip, pc)
	frames := runtime.CallersFrames(pc[:n])
	var stack []runtime.Frame
	for {
		frame, more := frames.Next()
		stack = append(stack, frame)
		if !more {
			break
		}
	}
	return &PanicError{Value: value, prefix: prefix, frames: stack}
}

// Error implements error.
func (e *PanicError) Error() string { return fmt.Sprintf("%s: %v", e.prefix, e.Value) }

// Unwrap returns the panic's value when it is an error.
func (e *PanicError) Unwrap() error {
	if err, ok := e.Value.(error); ok {
		return err
	}
	return nil
}

// Stack is the stack of the panic, innermost call first.
func (e *PanicError) Stack() []runtime.Frame { return e.frames }
