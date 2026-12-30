// Command server is the app's one binary. The role is the first argument:
// with none, or with `serve`, it is the web server on $PORT; `server worker`
// runs the job queue and `server migrate` applies the migrations (run.go).
//
// main only reads .env.development (on a developer machine) and hands the
// process environment to run, so tests can call run.
package main

import (
	"context"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

func main() {
	loadDevEnv(".env.development")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// loadDevEnv reads KEY=VALUE lines for a local run; variables already set
// win. Like Node's --env-file, it drops one pair of quotes around a value.
// The file is git-ignored and .dockerignore keeps it out of the image, so
// only a developer machine ever has one.
func loadDevEnv(path string) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: main passes the fixed name .env.development; tests pass a temporary file
	if err != nil {
		return
	}
	for line := range strings.Lines(string(data)) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		key, value = strings.TrimSpace(key), unquote(strings.TrimSpace(value))
		if _, set := os.LookupEnv(key); ok && !set && !strings.HasPrefix(key, "#") {
			_ = os.Setenv(key, value)
		}
	}
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}
