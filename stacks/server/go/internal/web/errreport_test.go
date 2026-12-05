package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/errreport"
	"__CRU_GO_MODULE__/internal/errreport/errreporttest"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/testkit"
)

// reportingApp is bareApp with the fake reporter.
func reportingApp(t *testing.T) (*App, *errreporttest.Recorder) {
	t.Helper()
	rec := &errreporttest.Recorder{}
	a, err := New(Deps{
		Config: config.Config{Env: config.Test, SessionSecret: testSecret},
		Log:    testkit.Logger(),
		Tasks:  tasks.New(nil, nil),
		Gate:   NoSignIn{},
		Report: rec,
	})
	if err != nil {
		t.Fatal(err)
	}
	return a, rec
}

// TestErrorsAreReported: every 500 and every panic goes to the reporter
// with the request's method, path and safe headers; an HTTPError a handler
// chose (a 403, a 404) does not.
func TestErrorsAreReported(t *testing.T) {
	cause := errors.New("the database is down")
	cases := []struct {
		name    string
		handler Handler
		want    int
	}{
		{"http error", func(*Ctx) (Response, error) { return Response{}, Error(http.StatusForbidden, "Not allowed") }, 0},
		{"not found", func(*Ctx) (Response, error) { return Response{}, NotFound() }, 0},
		{"plain error", func(*Ctx) (Response, error) { return Response{}, cause }, 1},
		{"panic", func(*Ctx) (Response, error) { panic(cause) }, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, rec := reportingApp(t)
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x?q=1", nil)
			r.Header.Set("Cookie", "session=secret")
			r.Header.Set("User-Agent", "browser/1.0")
			serve(a, Route{Method: "GET", Path: "/x", Kind: KindPage, Handler: tc.handler}, r)
			reports := rec.Reports()
			if len(reports) != tc.want {
				t.Fatalf("%d reports, want %d: %+v", len(reports), tc.want, reports)
			}
			if tc.want == 0 {
				return
			}
			got := reports[0]
			if !errors.Is(got.Err, cause) || !got.HasRequest {
				t.Fatalf("report: %+v", got)
			}
			if got.Request.Method != http.MethodGet || got.Request.Path != "/x" ||
				got.Request.Header.Get("User-Agent") != "browser/1.0" || got.Request.Header.Get("Cookie") != "" {
				t.Errorf("request in the report: %+v", got.Request)
			}
			var pe *errreport.PanicError
			if (tc.name == "panic") != errors.As(got.Err, &pe) {
				t.Errorf("a panic must be reported as a PanicError, and only a panic: %T", got.Err)
			}
		})
	}
}

// TestRawPanicIsReported: a panic outside the adapter (a raw handler) is
// reported by the recovery middleware, and the client still gets a 500.
func TestRawPanicIsReported(t *testing.T) {
	a, rec := reportingApp(t)
	h := a.logAndRecover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("raw handler broke") }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/raw", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", w.Code)
	}
	reports := rec.Reports()
	if len(reports) != 1 || reports[0].Panic != "raw handler broke" || reports[0].Request.Path != "/raw" {
		t.Fatalf("reports: %+v", reports)
	}
}
