package main

import (
	"context"
	"log/slog"
	"net/http"

	"__CRU_GO_MODULE__/internal/web"
)

// appFlags is empty: this repo is a port, and a port uses no feature flags
// (AGENTS.md). Unfinished work stays on its branch until it is done. So there
// is no flag client, and nothing here changes how a role runs.
//
// bin/use-stack keeps this file in a port. A new app gets flags.go instead;
// docs/port/finishing.md says how to switch when the port is done.
type appFlags struct{}

func newFlags(context.Context, func(string) string, string, *slog.Logger) (appFlags, error) {
	return appFlags{}, nil
}

func (appFlags) forWeb() web.Flags { return web.Flags{} }

func (appFlags) handler(next http.Handler) http.Handler { return next }

func (appFlags) close() {}
