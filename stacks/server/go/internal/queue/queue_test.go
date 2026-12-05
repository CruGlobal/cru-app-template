package queue_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"__CRU_GO_MODULE__/internal/model"
	"__CRU_GO_MODULE__/internal/queue"
	"__CRU_GO_MODULE__/internal/testkit"
)

const kindEcho queue.Kind = "echo"

type echo struct {
	Text string `json:"text"`
}

// noWait retries at once, so a test can step through the attempts.
func noWait(int) time.Duration { return 0 }

func newWorker(t *testing.T, pool *pgxpool.Pool, o queue.Options, h queue.Handler) *queue.Worker {
	t.Helper()
	w := queue.NewWorker(pool, testkit.Logger(), o)
	w.Handle(kindEcho, h)
	return w
}

func enqueue(t *testing.T, pool *pgxpool.Pool, opts ...queue.Option) int64 {
	t.Helper()
	id, err := queue.Enqueue(t.Context(), pool, kindEcho, echo{Text: "hello"}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func get(t *testing.T, pool *pgxpool.Pool, id int64) queue.Job {
	t.Helper()
	job, err := queue.Get(t.Context(), pool, id)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func runOne(t *testing.T, w *queue.Worker) bool {
	t.Helper()
	ran, err := w.RunOne(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return ran
}

// TestTwoWorkersOneJob is the two-at-once test for the claim: many workers
// ask for the same job at the same moment, and exactly one of them runs it.
func TestTwoWorkersOneJob(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	const workers = 8
	const rounds = 5
	for round := range rounds {
		var runs atomic.Int32
		id := enqueue(t, pool)
		fns := make([]func() error, workers)
		for i := range fns {
			// Each is its own Worker, as each worker process would be.
			w := newWorker(t, pool, queue.Options{}, func(context.Context, queue.Job) error {
				runs.Add(1)
				return nil
			})
			fns[i] = func() error {
				ran, err := w.RunOne(t.Context())
				if err == nil && !ran {
					return errNoJob
				}
				return err
			}
		}
		errs := testkit.Race(fns...)
		if won := testkit.Winners(errs); won != 1 {
			t.Fatalf("round %d: %d workers got the job, want exactly 1 (%v)", round, won, errs)
		}
		for _, err := range errs {
			if err != nil && !errors.Is(err, errNoJob) {
				t.Fatalf("round %d: a losing worker failed with %v, want a clean \"no job\"", round, err)
			}
		}
		if n := runs.Load(); n != 1 {
			t.Fatalf("round %d: the handler ran %d times, want 1", round, n)
		}
		if job := get(t, pool, id); job.Status != model.JobDone || job.Attempts != 1 {
			t.Fatalf("round %d: the job after the race: %+v", round, job)
		}
	}
}

var errNoJob = errors.New("no job was ready")

// TestManyJobsManyWorkers runs whole workers side by side on a pile of
// jobs: every job runs exactly once, and Run stops cleanly when told to.
func TestManyJobsManyWorkers(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	const jobs = 40
	var mu sync.Mutex
	seen := map[int64]int{}
	var done atomic.Int32
	ids := make([]int64, jobs)
	for i := range ids {
		ids[i] = enqueue(t, pool)
	}
	handler := func(_ context.Context, job queue.Job) error {
		mu.Lock()
		seen[job.ID]++
		mu.Unlock()
		done.Add(1)
		return nil
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var wg sync.WaitGroup
	for range 3 {
		w := newWorker(t, pool, queue.Options{Concurrency: 3, Poll: 10 * time.Millisecond}, handler)
		wg.Go(func() {
			if err := w.Run(ctx); err != nil {
				t.Errorf("Run: %v", err)
			}
		})
	}
	waitFor(t, "every job to run", func() bool { return done.Load() >= jobs })
	stop()
	wg.Wait()
	for _, id := range ids {
		if seen[id] != 1 {
			t.Errorf("job %d ran %d times, want 1", id, seen[id])
		}
		if job := get(t, pool, id); job.Status != model.JobDone {
			t.Errorf("job %d is %s, want done", id, job.Status)
		}
	}
}

// A job that fails is tried again, and stops being tried once it works.
func TestRetryUntilItWorks(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	var attempts []int
	w := newWorker(t, pool, queue.Options{Backoff: noWait}, func(_ context.Context, job queue.Job) error {
		attempts = append(attempts, job.Attempts)
		if job.Attempts < 3 {
			return errors.New("the mail server is down")
		}
		return nil
	})
	id := enqueue(t, pool)

	if !runOne(t, w) {
		t.Fatal("the first attempt did not run")
	}
	if job := get(t, pool, id); job.Status != model.JobQueued || job.Attempts != 1 || job.LastError != "the mail server is down" {
		t.Fatalf("after one failure: %+v", job)
	}
	if n, err := w.Drain(t.Context()); err != nil || n != 2 {
		t.Fatalf("drain ran %d more attempts (%v), want 2", n, err)
	}
	if job := get(t, pool, id); job.Status != model.JobDone || job.Attempts != 3 {
		t.Fatalf("after it worked: %+v", job)
	}
	if len(attempts) != 3 || attempts[0] != 1 || attempts[2] != 3 {
		t.Fatalf("the handler saw attempts %v, want [1 2 3]", attempts)
	}
	if runOne(t, w) {
		t.Fatal("a done job ran again")
	}
}

// Between tries the job waits for the backoff: no worker takes it early.
func TestRetryWaitsForTheBackoff(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	var asked []int
	backoff := func(attempt int) time.Duration {
		asked = append(asked, attempt)
		return time.Hour
	}
	w := newWorker(t, pool, queue.Options{Backoff: backoff}, func(context.Context, queue.Job) error { return errors.New("no") })
	id := enqueue(t, pool)
	if !runOne(t, w) {
		t.Fatal("the first attempt did not run")
	}
	job := get(t, pool, id)
	if wait := time.Until(job.RunAt); wait < 59*time.Minute || wait > 61*time.Minute {
		t.Fatalf("the next try is in %s, want about an hour", wait)
	}
	if len(asked) != 1 || asked[0] != 1 {
		t.Fatalf("the backoff was asked about attempts %v, want [1]", asked)
	}
	if runOne(t, w) {
		t.Fatal("the job was taken before its backoff was over")
	}
}

// The retries are bounded: after the last allowed attempt the job is marked
// failed and left alone.
func TestGivesUpAfterMaxAttempts(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	runs := 0
	w := newWorker(t, pool, queue.Options{Backoff: noWait}, func(context.Context, queue.Job) error {
		runs++
		return errors.New("still down")
	})
	id := enqueue(t, pool, queue.MaxAttempts(3))
	if n, err := w.Drain(t.Context()); err != nil || n != 3 {
		t.Fatalf("drain ran %d attempts (%v), want 3", n, err)
	}
	if job := get(t, pool, id); job.Status != model.JobFailed || job.Attempts != 3 || job.LastError != "still down" || runs != 3 {
		t.Fatalf("after the last attempt: %+v (handler ran %d times)", job, runs)
	}
	if runOne(t, w) {
		t.Fatal("a failed job ran again")
	}
}

func TestDefaultMaxAttempts(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	if job := get(t, pool, enqueue(t, pool)); job.MaxAttempts != queue.DefaultMaxAttempts || job.Status != model.JobQueued || job.Attempts != 0 {
		t.Fatalf("a new job: %+v", job)
	}
}

// TestEnqueueInATransaction: a job enqueued in the caller's transaction is
// invisible until the commit, and never exists after a rollback.
func TestEnqueueInATransaction(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	ctx := t.Context()
	runs := 0
	w := newWorker(t, pool, queue.Options{}, func(context.Context, queue.Job) error {
		runs++
		return nil
	})

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rolledBack, err := queue.Enqueue(ctx, tx, kindEcho, echo{Text: "never"})
	if err != nil {
		t.Fatal(err)
	}
	if runOne(t, w) {
		t.Fatal("a worker took a job whose transaction had not committed")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := queue.Get(ctx, pool, rolledBack); !errors.Is(err, queue.ErrNotFound) {
		t.Fatalf("the job outlived its rolled back transaction: %v", err)
	}
	if runOne(t, w) || runs != 0 {
		t.Fatal("a rolled back job ran")
	}

	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	committed, err := queue.Enqueue(ctx, tx, kindEcho, echo{Text: "now"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !runOne(t, w) || runs != 1 {
		t.Fatal("the committed job did not run")
	}
	if job := get(t, pool, committed); job.Status != model.JobDone {
		t.Fatalf("the committed job: %+v", job)
	}
}

// TestLeaseRunsOut: a worker that stops answering loses its job to another
// worker once the lease is over, and its late answer changes nothing.
func TestLeaseRunsOut(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	started, release := make(chan struct{}), make(chan struct{})
	stuck := newWorker(t, pool, queue.Options{Lease: 200 * time.Millisecond}, func(context.Context, queue.Job) error {
		close(started)
		<-release // a worker that hangs, deaf to its context
		return nil
	})
	var second []int
	healthy := newWorker(t, pool, queue.Options{}, func(_ context.Context, job queue.Job) error {
		second = append(second, job.Attempts)
		return nil
	})
	id := enqueue(t, pool)

	stuckDone := make(chan error, 1)
	go func() {
		_, err := stuck.RunOne(context.WithoutCancel(t.Context()))
		stuckDone <- err
	}()
	<-started
	if runOne(t, healthy) {
		t.Fatal("a second worker took a job whose lease was still running")
	}
	waitFor(t, "the lease to run out", func() bool { return runOne(t, healthy) })
	if job := get(t, pool, id); job.Status != model.JobDone || job.Attempts != 2 || len(second) != 1 || second[0] != 2 {
		t.Fatalf("after the takeover: %+v (second worker saw attempts %v)", job, second)
	}
	close(release)
	if err := <-stuckDone; err != nil {
		t.Fatalf("the late worker: %v", err)
	}
	if job := get(t, pool, id); job.Status != model.JobDone || job.Attempts != 2 {
		t.Fatalf("the late worker changed the job: %+v", job)
	}
}

// When the lease runs out on the last allowed attempt, the job is marked
// failed without running again.
func TestLeaseRunsOutOnTheLastAttempt(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	started, release := make(chan struct{}), make(chan struct{})
	stuck := newWorker(t, pool, queue.Options{Lease: 200 * time.Millisecond}, func(context.Context, queue.Job) error {
		close(started)
		<-release
		return nil
	})
	ranAgain := false
	healthy := newWorker(t, pool, queue.Options{}, func(context.Context, queue.Job) error {
		ranAgain = true
		return nil
	})
	id := enqueue(t, pool, queue.MaxAttempts(1))
	stuckDone := make(chan error, 1)
	go func() {
		_, err := stuck.RunOne(context.WithoutCancel(t.Context()))
		stuckDone <- err
	}()
	<-started
	waitFor(t, "the lease to run out", func() bool { return runOne(t, healthy) })
	close(release)
	if err := <-stuckDone; err != nil {
		t.Fatal(err)
	}
	job := get(t, pool, id)
	if job.Status != model.JobFailed || ranAgain || !strings.Contains(job.LastError, "never finished") {
		t.Fatalf("the job: %+v (ran again: %v)", job, ranAgain)
	}
}

// TestShutdownLetsARunningJobFinish: when Run is told to stop, the job in
// hand is not cut off. Run returns once it is done.
func TestShutdownLetsARunningJobFinish(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	started, release := make(chan struct{}), make(chan struct{})
	w := newWorker(t, pool, queue.Options{Concurrency: 1, Poll: 10 * time.Millisecond, Grace: time.Minute}, func(ctx context.Context, _ queue.Job) error {
		close(started)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	id := enqueue(t, pool)
	second := enqueue(t, pool, queue.After(50*time.Millisecond))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- w.Run(ctx) }()
	<-started
	stop()
	select {
	case err := <-stopped:
		t.Fatalf("Run returned (%v) while its job was still running", err)
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if job := get(t, pool, id); job.Status != model.JobDone || job.Attempts != 1 {
		t.Fatalf("the job in hand at shutdown: %+v", job)
	}
	// A stopping worker takes nothing new.
	if job := get(t, pool, second); job.Status != model.JobQueued || job.Attempts != 0 {
		t.Fatalf("a job was taken after the worker was told to stop: %+v", job)
	}
}

// TestShutdownPutsBackAJobThatRunsTooLong: a job still running when the
// grace time is over has its context ended and goes back in the queue. The
// cut-off attempt is not counted against it.
func TestShutdownPutsBackAJobThatRunsTooLong(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	started := make(chan struct{})
	w := newWorker(t, pool, queue.Options{Concurrency: 1, Poll: 10 * time.Millisecond, Grace: 100 * time.Millisecond}, func(ctx context.Context, _ queue.Job) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	id := enqueue(t, pool)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- w.Run(ctx) }()
	<-started
	stop()
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if job := get(t, pool, id); job.Status != model.JobQueued || job.Attempts != 0 || job.LastError != "" {
		t.Fatalf("the job cut off by the shutdown: %+v", job)
	}
}

func TestPanicIsAFailedAttempt(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	w := newWorker(t, pool, queue.Options{Backoff: noWait}, func(context.Context, queue.Job) error { panic("boom") })
	id := enqueue(t, pool)
	if !runOne(t, w) {
		t.Fatal("the job did not run")
	}
	if job := get(t, pool, id); job.Status != model.JobQueued || job.Attempts != 1 || !strings.Contains(job.LastError, "boom") {
		t.Fatalf("after a panic: %+v", job)
	}
}

// A worker leaves the kinds it has no handler for in the queue.
func TestUnknownKindStaysQueued(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	w := newWorker(t, pool, queue.Options{}, func(context.Context, queue.Job) error { return nil })
	id, err := queue.Enqueue(t.Context(), pool, "from_a_newer_release", echo{})
	if err != nil {
		t.Fatal(err)
	}
	if runOne(t, w) {
		t.Fatal("the worker took a job it has no handler for")
	}
	if job := get(t, pool, id); job.Status != model.JobQueued || job.Attempts != 0 {
		t.Fatalf("the job: %+v", job)
	}
}

func TestAfterDelaysAJob(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	w := newWorker(t, pool, queue.Options{}, func(context.Context, queue.Job) error { return nil })
	id := enqueue(t, pool, queue.After(time.Hour))
	if runOne(t, w) {
		t.Fatal("a delayed job ran early")
	}
	if wait := time.Until(get(t, pool, id).RunAt); wait < 59*time.Minute {
		t.Fatalf("the job is due in %s, want about an hour", wait)
	}
}

func TestTypedPayload(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	var got []echo
	w := queue.NewWorker(pool, testkit.Logger(), queue.Options{Backoff: noWait})
	w.Handle(kindEcho, queue.Typed(func(_ context.Context, p echo) error {
		got = append(got, p)
		return nil
	}))
	enqueue(t, pool)
	if !runOne(t, w) || len(got) != 1 || got[0] != (echo{Text: "hello"}) {
		t.Fatalf("the handler got %+v", got)
	}
	// A payload of the wrong shape fails the attempt; the handler is not called.
	id, err := queue.Enqueue(t.Context(), pool, kindEcho, []int{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	if !runOne(t, w) || len(got) != 1 {
		t.Fatalf("the handler was called with a payload that does not decode: %+v", got)
	}
	if job := get(t, pool, id); job.Status != model.JobQueued || !strings.Contains(job.LastError, "decode the payload") {
		t.Fatalf("the job: %+v", job)
	}
}

func TestEnqueueRefuses(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	if _, err := queue.Enqueue(t.Context(), pool, "", echo{}); err == nil {
		t.Error("an empty kind was accepted")
	}
	if _, err := queue.Enqueue(t.Context(), pool, kindEcho, func() {}); err == nil {
		t.Error("a payload that is not JSON was accepted")
	}
}

func TestRunNeedsAHandler(t *testing.T) {
	w := queue.NewWorker(nil, testkit.Logger(), queue.Options{})
	if err := w.Run(t.Context()); err == nil {
		t.Fatal("Run with no handlers must fail")
	}
}

func TestDefaultBackoff(t *testing.T) {
	want := map[int]time.Duration{
		1: 15 * time.Second, 2: 30 * time.Second, 3: time.Minute, 4: 2 * time.Minute,
		9: time.Hour, 10: time.Hour, 500: time.Hour, 0: 15 * time.Second,
	}
	for attempt, wait := range want {
		if got := queue.DefaultBackoff(attempt); got != wait {
			t.Errorf("DefaultBackoff(%d) = %s, want %s", attempt, got, wait)
		}
	}
}

// waitFor polls until ok or ten seconds pass.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
