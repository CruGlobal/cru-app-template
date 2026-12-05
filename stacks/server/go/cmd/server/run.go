package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/db"
	"__CRU_GO_MODULE__/internal/errreport"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/web"
)

const usage = `usage: server [serve]

  serve     run the web server on $PORT (default 8080); the default

Settings come from the environment: APP_ENV, PORT, SESSION_SECRET, and
DATABASE_URL or DATABASE_HOST, DATABASE_NAME and DATABASE_USER.
`

// shutdownGrace is how long serve waits for open requests after SIGTERM.
// Cloud Run kills the container 10 seconds after SIGTERM and ECS after 30,
// so this fits inside both.
const shutdownGrace = 8 * time.Second

// run is the whole program: it returns the exit code. Logs are JSON lines
// on stdout, which Datadog parses into fields; usage and fatal errors go to
// stderr.
func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	command := "serve"
	switch len(args) {
	case 0:
	case 1:
		command = args[0]
	default:
		_, _ = io.WriteString(stderr, usage)
		return 2
	}
	log := slog.New(slog.NewJSONHandler(stdout, nil))
	var err error
	switch command {
	case "serve":
		err = serve(ctx, getenv, log)
	default:
		_, _ = io.WriteString(stderr, usage)
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "server %s: %v\n", command, err)
		return 1
	}
	return 0
}

func serve(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	// Error reports go to Flightdeck. Close sends what is queued before
	// serve returns, and so before main calls os.Exit.
	report := errreport.New(cfg.ErrReport)
	defer report.Close()
	// Who may use the app. This is the one place sign-in plugs in (see
	// web.Gate).
	// CRU:IAP
	gate := iapGate{log: log}
	// /CRU:IAP
	// CRU:ECS // ECS has no IAP in front, so this app has no sign-in: every
	// CRU:ECS // page and form is open to anyone who can reach it. Add a
	// CRU:ECS // real web.Gate before the app holds real data.
	// CRU:ECS gate := web.NoSignIn{}
	pool, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	// The pool connects lazily. Ping once, so a wrong setting stops the
	// start here instead of failing the first request.
	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("db: ping: %w", err)
	}

	app, err := web.New(web.Deps{
		Config: cfg,
		Log:    log,
		Tasks:  tasks.New(pool),
		Gate:   gate,
		Report: report,
	})
	if err != nil {
		return err
	}
	return listen(ctx, cfg, log, app)
}

// listen serves handler on $PORT until ctx ends, then gives open requests
// shutdownGrace to finish.
func listen(ctx context.Context, cfg config.Config, log *slog.Logger, handler http.Handler) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", net.JoinHostPort("", cfg.Port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	log.Info("listening", "addr", ln.Addr().String(), "env", string(cfg.Env))

	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	select {
	case err := <-failed:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	log.Info("shutting down")
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
	defer cancel()
	if err := srv.Shutdown(stopCtx); err != nil {
		if !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("shutdown: %w", err)
		}
		// A request outlasted the grace. Cut it off: the platform is about to
		// kill the container anyway, and this is still a normal stop.
		log.Warn("requests still running after the shutdown grace; closing them")
		if err := srv.Close(); err != nil {
			return fmt.Errorf("close: %w", err)
		}
	}
	if err := <-failed; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
