package flags

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	cruflags "github.com/CruGlobal/cru-flags"
)

// flagService is a fake flag service. It serves a document with the example
// flag set to on, or answers status when status is not 200, and counts the
// requests it gets.
type flagService struct {
	URL    string
	hits   atomic.Int64
	mu     sync.Mutex
	on     bool
	status int
}

func newFlagService(t *testing.T, on bool) *flagService {
	t.Helper()
	s := &flagService{on: on, status: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.hits.Add(1)
		s.mu.Lock()
		on, status := s.on, s.status
		s.mu.Unlock()
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_, _ = fmt.Fprintf(w, `{"Version": 1, "Flags": {%q: {"Enabled": %t}, "other": {"Enabled": true}}}`, ExampleTaskSummary, on)
	}))
	t.Cleanup(srv.Close)
	s.URL = srv.URL
	return s
}

func (s *flagService) set(on bool, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on, s.status = on, status
}

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

func readyCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// TestNoURLBuildsNoClient: with no URL, New builds no client at all, so
// nothing is ever fetched and every flag reads off. The official client
// would fall back to reading CRU_FLAGS_URL itself; settings come only
// through internal/config, so New must never get that far. The environment
// here points at a live flag service to prove it is never asked.
func TestNoURLBuildsNoClient(t *testing.T) {
	svc := newFlagService(t, true)
	t.Setenv(cruflags.URLEnvVar, svc.URL)
	for _, mode := range []RefreshMode{Background, OnDemand, ""} {
		f := New(Settings{Mode: mode}, discard())
		if _, ok := f.(Off); !ok {
			t.Fatalf("New with no URL (mode %q) = %T, want Off", mode, f)
		}
		f.Ready(readyCtx(t))
		f.Refresh(t.Context())
		if f.Enabled(ExampleTaskSummary) || f.Enabled("other") {
			t.Fatal("a flag reads on with no URL")
		}
		f.Close()
	}
	time.Sleep(50 * time.Millisecond) // a background poller would have fetched by now
	if n := svc.hits.Load(); n != 0 {
		t.Fatalf("the flag service got %d requests with no URL set, want 0", n)
	}
}

// TestClientReadsFlags: both refresh modes read the document; only
// "Enabled": true is on, and an unknown flag is off.
func TestClientReadsFlags(t *testing.T) {
	for _, mode := range []RefreshMode{Background, OnDemand} {
		t.Run(string(mode), func(t *testing.T) {
			svc := newFlagService(t, true)
			f := New(Settings{URL: svc.URL, Mode: mode}, discard())
			t.Cleanup(f.Close)
			if _, ok := f.(client); !ok {
				t.Fatalf("New with a URL = %T, want the real client", f)
			}
			f.Ready(readyCtx(t))
			if !f.Enabled(ExampleTaskSummary) || !f.Enabled("other") || f.Enabled("missing") {
				t.Fatal("want the example flag and other on, missing off")
			}
		})
	}
}

// refreshAfter refreshes f with a fetch that starts after the change just
// made to the service. An on-demand read starts a fetch of its own and the
// first Refresh may share it, so it refreshes twice; the sleep lets the
// clock pass the poll interval.
func refreshAfter(t *testing.T, f client) {
	t.Helper()
	for range 2 {
		time.Sleep(2 * time.Millisecond)
		f.Refresh(readyCtx(t))
	}
}

// TestOnDemandRefresh: Refresh picks up a flip, and an outage keeps the last
// good document. The service's failure is logged once, as a warning.
func TestOnDemandRefresh(t *testing.T) {
	svc := newFlagService(t, false)
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	f := newClient(cruflags.Options{URL: svc.URL, RefreshMode: cruflags.OnDemand, PollInterval: time.Nanosecond}, log)
	t.Cleanup(f.Close)
	f.Ready(readyCtx(t))
	if f.Enabled(ExampleTaskSummary) {
		t.Fatal("the example flag reads on before the flip")
	}

	svc.set(true, http.StatusOK)
	refreshAfter(t, f)
	if !f.Enabled(ExampleTaskSummary) {
		t.Fatal("Refresh did not pick up the flip")
	}

	svc.set(false, http.StatusInternalServerError)
	refreshAfter(t, f)
	if !f.Enabled(ExampleTaskSummary) {
		t.Fatal("an outage must keep the last good document")
	}
	if got := logs.String(); !strings.Contains(got, `"level":"WARN","msg":"flag service","health":"failing"`) {
		t.Fatalf("the outage was not logged as a warning:\n%s", got)
	}
}
