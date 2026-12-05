// Package flags reads the app's feature flags from Cru's flag service, with
// the official client, github.com/CruGlobal/cru-flags. It is the only
// package that imports the client (.golangci.yml's depguard rule says so).
// The rest of the app asks a Flags.
//
// Off is every flag's safe state. With no CRU_FLAGS_URL (on a laptop, in CI
// and in tests) New builds no client at all, and every flag reads off. An
// unknown flag, a flag service that is down, and a document that has not
// arrived yet all read off too.
//
// Every flag the app reads is a Name in names.go. Tests use
// internal/flags/flagsfake to turn flags on.
//
// bin/use-stack leaves this package out of a port, which uses no flags.
package flags

import (
	"context"
	"log/slog"

	cruflags "github.com/CruGlobal/cru-flags"
)

// Name is a flag's name, as `cru application flags create <name>` made it.
type Name string

// Flags is the flag service as the app sees it.
type Flags interface {
	// Enabled reports whether a flag is on. It never blocks and never
	// fails: anything it cannot answer reads off.
	Enabled(name Name) bool
	// Ready waits for the first fetch, or for ctx. Call it once at start
	// with a deadline, so the first requests see real flags.
	Ready(ctx context.Context)
	// Refresh fetches the flags if they are 30 seconds old, and waits for
	// the fetch or for ctx. Only the on-demand refresh mode needs it.
	Refresh(ctx context.Context)
	// Close stops the client's background work, if it has any.
	Close()
}

// RefreshMode is how the client keeps its flags current.
type RefreshMode string

// The refresh modes, named as CRU_FLAGS_REFRESH_MODE names them.
const (
	// Background polls on a goroutine every 30 seconds. It needs CPU
	// between requests.
	Background RefreshMode = "background"
	// OnDemand polls nothing: Refresh fetches when the flags are 30 seconds
	// old. It is for a process that gets CPU only during requests.
	OnDemand RefreshMode = "on-demand"
)

// Settings is what New needs.
type Settings struct {
	// URL is CRU_FLAGS_URL. Empty means every flag is off and no client is
	// built.
	URL string
	// Mode is the refresh mode. Anything but OnDemand is Background.
	Mode RefreshMode
}

// New returns the flags for s: Off when s.URL is empty, the real client
// otherwise. log gets one line when the flag service starts failing and one
// when it recovers, never one per failed fetch.
func New(s Settings, log *slog.Logger) Flags {
	if s.URL == "" {
		return Off{}
	}
	mode := cruflags.Background
	if s.Mode == OnDemand {
		mode = cruflags.OnDemand
	}
	return newClient(cruflags.Options{URL: s.URL, RefreshMode: mode}, log)
}

func newClient(opts cruflags.Options, log *slog.Logger) client {
	opts.OnError = func(e cruflags.HealthEvent) {
		if e.Err != nil {
			log.Warn("flag service", "health", string(e.Kind), "error", e.Err.Error())
			return
		}
		log.Info("flag service", "health", string(e.Kind))
	}
	return client{c: cruflags.New(opts)}
}

// client is Flags on the official client. The client brings its own polling,
// ETag revalidation, time limits and last-known-good document, so nothing
// here adds retries, caching or timeouts of its own.
type client struct {
	c *cruflags.Client
}

func (f client) Enabled(name Name) bool { return f.c.Enabled(string(name)) }

func (f client) Ready(ctx context.Context) { f.c.Ready(ctx) }

func (f client) Refresh(ctx context.Context) { f.c.Refresh(ctx) }

func (f client) Close() { f.c.Close() }

// Off is Flags with no flag service: every flag is off, and it never makes a
// request.
type Off struct{}

// Enabled is always false.
func (Off) Enabled(Name) bool { return false }

// Ready returns at once.
func (Off) Ready(context.Context) {}

// Refresh does nothing.
func (Off) Refresh(context.Context) {}

// Close does nothing.
func (Off) Close() {}
