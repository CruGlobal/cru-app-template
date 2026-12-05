package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"__CRU_GO_MODULE__/internal/flags"
)

// flagService counts the requests a fake flag service gets.
func flagService(t *testing.T) (string, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, `{"Version": 1, "Flags": {"example_task_summary": {"Enabled": true}}}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &hits
}

func envOf(pairs map[string]string) func(string) string {
	return func(k string) string { return pairs[k] }
}

// TestNewFlagsByRole: the web role refreshes on demand and the worker in
// the background, unless CRU_FLAGS_REFRESH_MODE says otherwise. Each waits
// for the first fetch, so the flags are real from the first request.
func TestNewFlagsByRole(t *testing.T) {
	url, _ := flagService(t)
	log := slog.New(slog.DiscardHandler)
	cases := []struct {
		role, override string
		want           flags.RefreshMode
	}{
		{"serve", "", flags.OnDemand},
		{"worker", "", flags.Background},
		{"serve", "background", flags.Background},
		{"worker", "on-demand", flags.OnDemand},
	}
	for _, tc := range cases {
		fl, err := newFlags(t.Context(), envOf(map[string]string{"CRU_FLAGS_URL": url, "CRU_FLAGS_REFRESH_MODE": tc.override}), tc.role, log)
		if err != nil {
			t.Fatal(err)
		}
		if fl.mode != tc.want {
			t.Errorf("%s with CRU_FLAGS_REFRESH_MODE=%q: mode %q, want %q", tc.role, tc.override, fl.mode, tc.want)
		}
		if !fl.flags.Enabled(flags.ExampleTaskSummary) {
			t.Errorf("%s: the first fetch had not landed when newFlags returned", tc.role)
		}
		fl.close()
	}
	if _, err := newFlags(t.Context(), envOf(map[string]string{"CRU_FLAGS_REFRESH_MODE": "never"}), "serve", log); err == nil {
		t.Fatal("an unknown CRU_FLAGS_REFRESH_MODE must stop the start")
	}
}

// TestNewFlagsWithoutURL: no CRU_FLAGS_URL, no client.
func TestNewFlagsWithoutURL(t *testing.T) {
	fl, err := newFlags(t.Context(), envOf(nil), "serve", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fl.flags.(flags.Off); !ok {
		t.Fatalf("flags with no URL = %T, want flags.Off", fl.flags)
	}
}

// TestOnDemandHandler: on demand, every request but GET /up refreshes the
// flags first. In the background mode the handler is left as it is.
func TestOnDemandHandler(t *testing.T) {
	url, hits := flagService(t)
	log := slog.New(slog.DiscardHandler)
	fl, err := newFlags(t.Context(), envOf(map[string]string{"CRU_FLAGS_URL": url, "CRU_FLAGS_REFRESH_MODE": "on-demand"}), "serve", log)
	if err != nil {
		t.Fatal(err)
	}
	defer fl.close()
	// The client fetches only when its flags are 30 seconds old, so count
	// the Refresh calls themselves.
	rec := &recordingFlags{Flags: fl.flags}
	fl.flags = rec
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := fl.handler(ok)
	for _, path := range []string{"/", "/up", "/tasks/1"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
	}
	if got := rec.refreshes.Load(); got != 2 {
		t.Fatalf("refreshes: %d, want 2 (/ and /tasks/1, not /up)", got)
	}
	if hits.Load() == 0 {
		t.Fatal("the flag service was never asked")
	}

	bgRec := &recordingFlags{Flags: flags.Off{}}
	bg := appFlags{flags: bgRec, mode: flags.Background}
	bg.handler(ok).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	if got := bgRec.refreshes.Load(); got != 0 {
		t.Fatalf("background mode refreshed %d times from a request, want 0", got)
	}
}

type recordingFlags struct {
	flags.Flags
	refreshes atomic.Int64
}

func (r *recordingFlags) Refresh(ctx context.Context) {
	r.refreshes.Add(1)
	r.Flags.Refresh(ctx)
}
