package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/flags"
	"__CRU_GO_MODULE__/internal/web"
)

// flagsReadyWait is how long a role waits for the first flag fetch before it
// carries on. Until a fetch lands, every flag reads off.
const flagsReadyWait = 3 * time.Second

// newFlags builds the feature-flag client for one role ("serve" or
// "worker") and waits up to flagsReadyWait for its first fetch, so the first
// requests after a deploy see real flags. With no CRU_FLAGS_URL there is no
// client and every flag is off.
//
// The two roles refresh differently. Cloud Run gives a web service CPU only
// while it handles a request (the platform's default), so a background
// poller would stall between requests: the web role refreshes on demand
// instead, before a request, at most once every 30 seconds. The worker
// keeps its CPU, on Cloud Run and on ECS, so it polls in the background.
// CRU_FLAGS_REFRESH_MODE overrides both.
//
// bin/use-stack keeps this file in a new app. A port, which uses no flags,
// gets flags_none.go instead.
func newFlags(ctx context.Context, getenv func(string) string, role string, log *slog.Logger) (appFlags, error) {
	cfg, err := config.LoadFlags(getenv)
	if err != nil {
		return appFlags{}, err
	}
	mode := flags.Background
	if role == "serve" {
		mode = flags.OnDemand
	}
	if cfg.RefreshMode != "" {
		mode = flags.RefreshMode(cfg.RefreshMode)
	}
	f := flags.New(flags.Settings{URL: cfg.URL, Mode: mode}, log)
	readyCtx, cancel := context.WithTimeout(ctx, flagsReadyWait)
	f.Ready(readyCtx)
	cancel()
	return appFlags{flags: f, mode: mode}, nil
}

// appFlags is one role's flags and how they refresh.
type appFlags struct {
	flags flags.Flags
	mode  flags.RefreshMode
}

// forWeb is what the web layer reads flags from (web.Deps.Flags).
func (a appFlags) forWeb() web.Flags { return a.flags }

// handler refreshes the flags before each request when they refresh on
// demand. GET /up skips it: it answers from the process alone.
func (a appFlags) handler(next http.Handler) http.Handler {
	if a.mode != flags.OnDemand {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/up" {
			a.flags.Refresh(r.Context())
		}
		next.ServeHTTP(w, r)
	})
}

// close stops the client's background work.
func (a appFlags) close() { a.flags.Close() }
