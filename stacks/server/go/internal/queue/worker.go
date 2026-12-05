package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"__CRU_GO_MODULE__/internal/db/sqlcdb"
	"__CRU_GO_MODULE__/internal/errreport"
)

// Handler does the work of one job. Return nil when it is done and an error
// to have it tried again later. Stop early when ctx ends: it ends when the
// attempt has run for the whole lease, and when a shutdown has waited long
// enough.
type Handler func(ctx context.Context, job Job) error

// Typed wraps a handler that takes the payload as its own struct, decoded
// from the job's JSON. A payload that does not decode fails the attempt.
func Typed[T any](fn func(ctx context.Context, payload T) error) Handler {
	return func(ctx context.Context, job Job) error {
		var payload T
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return fmt.Errorf("decode the payload: %w", err)
		}
		return fn(ctx, payload)
	}
}

// Options tunes a Worker. A zero field gets its default.
type Options struct {
	// Concurrency is how many jobs run at once in this process (default 2).
	Concurrency int
	// Poll is how long an idle worker waits before it looks again
	// (default 1s).
	Poll time.Duration
	// Lease is the longest one attempt may run (default 5m). The handler's
	// context ends then. If the worker dies, the job can be taken again
	// once the lease has run out.
	Lease time.Duration
	// Backoff is the wait before the next try, given the number of the
	// attempt that just failed, from 1. The default doubles from 15s
	// (15s, 30s, 1m, 2m, ...) and stops growing at one hour.
	Backoff func(attempt int) time.Duration
	// Grace is how long Run waits for running jobs when it is told to stop
	// (default 20s). After that their contexts end, and a job that stops
	// is put back without counting the attempt.
	Grace time.Duration
	// Report gets every job that fails for good and every panic in a
	// handler (internal/errreport). Nil reports nothing.
	Report errreport.Reporter
}

// DefaultBackoff doubles from 15 seconds and stops growing at one hour.
func DefaultBackoff(attempt int) time.Duration {
	const first, longest = 15 * time.Second, time.Hour
	wait := first
	for range attempt - 1 {
		wait *= 2
		if wait >= longest {
			return longest
		}
	}
	return wait
}

// bookkeeping is how long one status update may take. These updates run
// even when the worker is stopping.
const bookkeeping = 10 * time.Second

// Worker takes jobs and runs their handlers. Build it with NewWorker, add
// the handlers with Handle, then call Run.
type Worker struct {
	q        *sqlcdb.Queries
	log      *slog.Logger
	o        Options
	handlers map[Kind]Handler
}

// NewWorker builds a Worker on db (the pool).
func NewWorker(db sqlcdb.DBTX, log *slog.Logger, o Options) *Worker {
	if o.Concurrency <= 0 {
		o.Concurrency = 2
	}
	if o.Poll <= 0 {
		o.Poll = time.Second
	}
	if o.Lease <= 0 {
		o.Lease = 5 * time.Minute
	}
	if o.Backoff == nil {
		o.Backoff = DefaultBackoff
	}
	if o.Grace <= 0 {
		o.Grace = 20 * time.Second
	}
	if o.Report == nil {
		o.Report = errreport.Noop{}
	}
	return &Worker{q: sqlcdb.New(db), log: log, o: o, handlers: map[Kind]Handler{}}
}

// Handle sets the handler for a kind. Call it before Run. A worker only
// takes jobs of the kinds it has a handler for; a job of any other kind
// stays queued, where a newer worker can find it.
func (w *Worker) Handle(kind Kind, h Handler) {
	if kind == "" || h == nil {
		panic("queue: Handle needs a kind and a handler")
	}
	if _, dup := w.handlers[kind]; dup {
		panic("queue: two handlers for kind " + string(kind))
	}
	w.handlers[kind] = h
}

// Run takes and runs jobs until ctx ends, then shuts down gracefully: it
// takes no new job, gives the running ones Grace to finish, and puts back
// any that are still going after that. It returns when every job it took is
// accounted for.
func (w *Worker) Run(ctx context.Context) error {
	if len(w.handlers) == 0 {
		return errors.New("queue: the worker has no handlers")
	}
	// Jobs run under their own context, so the signal that stops the
	// worker does not cut them off mid-way.
	jobCtx, stopJobs := context.WithCancel(context.WithoutCancel(ctx))
	defer stopJobs()
	var wg sync.WaitGroup
	for range w.o.Concurrency {
		wg.Go(func() { w.loop(ctx, jobCtx) })
	}
	<-ctx.Done()
	idle := make(chan struct{})
	go func() {
		wg.Wait()
		close(idle)
	}()
	grace := time.NewTimer(w.o.Grace)
	defer grace.Stop()
	select {
	case <-idle:
	case <-grace.C:
		w.log.Warn("queue: jobs still running after the grace time; stopping them", "grace", w.o.Grace.String())
		stopJobs()
		<-idle
	}
	return nil
}

// loop is one of Run's goroutines: take a job, run it, repeat. With nothing
// to do, or after an error, it waits Poll.
func (w *Worker) loop(ctx, jobCtx context.Context) {
	wait := time.NewTimer(0)
	defer wait.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wait.C:
		}
		ran, err := w.runOne(ctx, jobCtx)
		if err != nil && ctx.Err() == nil {
			w.log.ErrorContext(ctx, "queue: worker error", "error", err.Error())
		}
		if ran && err == nil {
			wait.Reset(0)
		} else {
			wait.Reset(w.o.Poll)
		}
	}
}

// RunOne takes at most one ready job and runs it. ran is false when no job
// was ready. Tests use it to step the queue by hand.
func (w *Worker) RunOne(ctx context.Context) (ran bool, err error) {
	return w.runOne(ctx, ctx)
}

// Drain runs ready jobs one after another until none is ready, and returns
// how many it ran. Jobs waiting for a later run time are left alone.
func (w *Worker) Drain(ctx context.Context) (int, error) {
	n := 0
	for {
		ran, err := w.runOne(ctx, ctx)
		if err != nil || !ran {
			return n, err
		}
		n++
	}
}

func (w *Worker) kinds() []string {
	kinds := make([]string, 0, len(w.handlers))
	for kind := range w.handlers {
		kinds = append(kinds, string(kind))
	}
	slices.Sort(kinds)
	return kinds
}

// runOne claims one job under ctx and runs its handler under jobCtx.
func (w *Worker) runOne(ctx, jobCtx context.Context) (bool, error) {
	row, err := w.q.ClaimJob(ctx, sqlcdb.ClaimJobParams{Kinds: w.kinds(), LeaseSeconds: w.o.Lease.Seconds()})
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("queue: claim: %w", err)
	}
	job := fromRow(row)
	// Closing a job must work while the worker is stopping too.
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeeping)
	defer cancel()

	reportCtx := errreport.WithJob(ctx, errreport.Job{Kind: string(job.Kind), ID: job.ID, Attempts: job.Attempts})
	if job.Attempts > job.MaxAttempts {
		// The claim took over a job whose last allowed attempt never
		// reported back: its worker died or ran past the lease.
		w.o.Report.Error(reportCtx, errors.New("queue: job failed for good: the last attempt never finished"))
		return true, w.close(closeCtx, job, "failed", func() (int64, error) {
			return w.q.FailJob(closeCtx, sqlcdb.FailJobParams{ID: row.ID, Attempts: row.Attempts, LastError: "the last attempt never finished: the worker stopped or ran past its lease"})
		})
	}

	runErr := w.call(jobCtx, job)
	switch {
	case runErr == nil:
		return true, w.close(closeCtx, job, "done", func() (int64, error) {
			return w.q.FinishJob(closeCtx, sqlcdb.FinishJobParams{ID: row.ID, Attempts: row.Attempts})
		})
	case jobCtx.Err() != nil:
		// The worker is shutting down and cut the job short. That is not
		// the job's fault: put it back and do not count the attempt.
		return true, w.close(closeCtx, job, "released", func() (int64, error) {
			return w.q.ReleaseJob(closeCtx, sqlcdb.ReleaseJobParams{ID: row.ID, Attempts: row.Attempts})
		})
	case job.Attempts >= job.MaxAttempts:
		w.log.ErrorContext(ctx, "queue: job failed for good", "job_id", job.ID, "kind", string(job.Kind), "attempts", job.Attempts, "error", runErr.Error())
		w.o.Report.Error(reportCtx, runErr)
		return true, w.close(closeCtx, job, "failed", func() (int64, error) {
			return w.q.FailJob(closeCtx, sqlcdb.FailJobParams{ID: row.ID, Attempts: row.Attempts, LastError: runErr.Error()})
		})
	default:
		// A panic is a bug, so it is reported at once, not only when the
		// job runs out of attempts.
		var panicked *errreport.PanicError
		if errors.As(runErr, &panicked) {
			w.o.Report.Error(reportCtx, runErr)
		}
		delay := w.o.Backoff(job.Attempts)
		w.log.WarnContext(ctx, "queue: job failed, will retry", "job_id", job.ID, "kind", string(job.Kind), "attempt", job.Attempts, "retry_in", delay.String(), "error", runErr.Error())
		return true, w.close(closeCtx, job, "retry", func() (int64, error) {
			return w.q.RetryJob(closeCtx, sqlcdb.RetryJobParams{ID: row.ID, Attempts: row.Attempts, DelaySeconds: delay.Seconds(), LastError: runErr.Error()})
		})
	}
}

// call runs the handler for at most the lease, and turns a panic into an
// error so one bad job cannot take the worker down.
func (w *Worker) call(jobCtx context.Context, job Job) (err error) {
	h, ok := w.handlers[job.Kind]
	if !ok {
		return fmt.Errorf("no handler for kind %q", job.Kind)
	}
	ctx, cancel := context.WithTimeout(jobCtx, w.o.Lease)
	defer cancel()
	defer func() {
		if rec := recover(); rec != nil {
			err = errreport.Recovered("panic in the handler", rec)
		}
	}()
	return h(ctx, job)
}

// close runs one closing statement. When it matches no row, the lease ran
// out and another worker has the job; this worker's result is dropped.
func (w *Worker) close(ctx context.Context, job Job, outcome string, stmt func() (int64, error)) error {
	n, err := stmt()
	if err != nil {
		return fmt.Errorf("queue: mark job %d %s: %w", job.ID, outcome, err)
	}
	if n == 0 {
		w.log.WarnContext(ctx, "queue: the lease ran out before the job reported back; another worker has it", "job_id", job.ID, "kind", string(job.Kind), "outcome", outcome)
		return nil
	}
	w.log.InfoContext(ctx, "queue: job closed", "job_id", job.ID, "kind", string(job.Kind), "attempt", job.Attempts, "outcome", outcome)
	return nil
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
