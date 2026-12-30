package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/db"
	"__CRU_GO_MODULE__/internal/errreport"
	"__CRU_GO_MODULE__/internal/notify"
	"__CRU_GO_MODULE__/internal/queue"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/web"
)

const usage = `usage: server [serve | worker | migrate]

  serve     run the web server on $PORT (default 8080); the default
  worker    run the job queue worker (it answers /up on $PORT)
  migrate   apply the database migrations, then exit

Settings come from the environment: APP_ENV, PORT, SESSION_SECRET,
DATABASE_URL or DATABASE_HOST, DATABASE_NAME and DATABASE_USER, and on Cloud
Run IAP_AUDIENCE (sign-in; serve needs it). A new app also reads
CRU_FLAGS_URL (feature flags; unset, every flag is off); a port has no flags.
`

// shutdownGrace is how long serve waits for open requests after SIGTERM.
// Cloud Run kills the container 10 seconds after SIGTERM and ECS after 30,
// so this fits inside both.
const shutdownGrace = 8 * time.Second

// workerGrace is how long the worker waits for running jobs after SIGTERM.
// It ends before Cloud Run's 10 seconds, and a job that is still going is
// put back in the queue for the next worker.
const workerGrace = 8 * time.Second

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
	// The role is the first argument, and one image runs all three. Each
	// role is runtime-neutral: it is only a command, which Terraform sets.
	//   - serve: the web service (no argument, so the image's CMD is just
	//     ["/server"]).
	//   - worker: a second service from the same image, with the command
	//     ["/server", "worker"]. On Cloud Run a worker service; on ECS a
	//     `daemon` entry in the module's services list (no load balancer).
	//   - migrate: the module's database_migrations command,
	//     ["/server", "migrate"]. On Cloud Run the pre-deploy db-migrate
	//     job; on ECS the db-migrate task the deploy runs first. Migrations
	//     run only here, never from serve's start or the image's entrypoint.
	var err error
	switch command {
	case "serve":
		err = serve(ctx, getenv, log)
	case "worker":
		err = worker(ctx, getenv, log)
	case "migrate":
		err = migrate(ctx, getenv, log)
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
	// Who may use the app. newGate (gate_iap.go on Cloud Run, gate_open.go
	// on ECS; bin/use-stack keeps one) is the one place sign-in plugs in
	// (see web.Gate). It is built before the database is opened, so a
	// sign-in setting that is wrong stops the start at once.
	gate, err := newGate(cfg, getenv, log)
	if err != nil {
		return err
	}
	// Feature flags: flags.go in a new app, flags_none.go in a port, which
	// has none (bin/use-stack keeps one).
	fl, err := newFlags(ctx, getenv, "serve", log)
	if err != nil {
		return err
	}
	defer fl.close()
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
		Tasks:  tasks.New(pool, notify.Log{Logger: log}),
		Gate:   gate,
		Flags:  fl.forWeb(),
		Report: report,
	})
	if err != nil {
		return err
	}
	return listen(ctx, cfg, log, fl.handler(app))
}

// worker runs the job queue until SIGTERM. It also answers GET /up on $PORT
// and nothing else, because a Cloud Run service must listen on its port to
// count as started. Like the web role's /up it answers from the process
// alone and never touches the database. The worker serves no page and needs
// no sign-in.
func worker(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	// Jobs that fail for good, and panics, go to Flightdeck. Close sends
	// what is queued before the worker returns.
	report := errreport.New(cfg.ErrReport)
	defer report.Close()
	// The worker's flags poll in the background (flags.go says why). Hand
	// fl to a job handler that needs to read a flag.
	fl, err := newFlags(ctx, getenv, "worker", log)
	if err != nil {
		return err
	}
	defer fl.close()
	pool, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("db: ping: %w", err)
	}

	w := queue.NewWorker(pool, log, queue.Options{Grace: workerGrace, Report: report})
	// Every package with job handlers registers them here.
	tasks.New(pool, notify.Log{Logger: log}).Register(w)

	health := http.NewServeMux()
	health.HandleFunc("GET /up", func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(rw, `{"status":"ok"}`)
	})

	// The two halves stop together: when either ends, the other is told to.
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var listenErr, runErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		defer stop()
		listenErr = listen(ctx, cfg, log, health)
	})
	wg.Go(func() {
		defer stop()
		log.Info("worker started")
		runErr = w.Run(ctx)
		log.Info("worker stopped")
	})
	wg.Wait()
	return errors.Join(listenErr, runErr)
}

// migrate applies the migrations that have not run yet, then returns. It is
// the only place migrations run.
func migrate(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	// A failed migration stops the deploy, so it is reported too. Close
	// sends the report before migrate returns.
	report := errreport.New(cfg.ErrReport)
	defer report.Close()
	pool, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	applied, err := db.Migrate(ctx, pool, log)
	if err != nil {
		report.Error(ctx, err)
		return err
	}
	log.Info("migrate done", "applied", len(applied))
	return nil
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
