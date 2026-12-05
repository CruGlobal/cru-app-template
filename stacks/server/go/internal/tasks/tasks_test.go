package tasks_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"__CRU_GO_MODULE__/internal/model"
	"__CRU_GO_MODULE__/internal/notify/notifyfake"
	"__CRU_GO_MODULE__/internal/queue"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/testkit"
)

// fixture is a service on a fresh database, with a worker to run its jobs.
type fixture struct {
	*tasks.Service
	notifier *notifyfake.Fake
	worker   *queue.Worker
	pool     *pgxpool.Pool
}

func newService(t *testing.T) (*fixture, *notifyfake.Fake) {
	t.Helper()
	notifier := &notifyfake.Fake{}
	pool := testkit.NewDB(t).Pool
	svc := tasks.New(pool, notifier)
	worker := queue.NewWorker(pool, testkit.Logger(), queue.Options{Backoff: func(int) time.Duration { return time.Hour }})
	svc.Register(worker)
	return &fixture{Service: svc, notifier: notifier, worker: worker, pool: pool}, notifier
}

// runJobs runs every job that is ready and returns how many it ran.
func (f *fixture) runJobs(t *testing.T) int {
	t.Helper()
	n, err := f.worker.Drain(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// jobs counts the rows of jobs by status.
func (f *fixture) jobs(t *testing.T, status model.JobStatus) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(t.Context(), "SELECT count(*) FROM jobs WHERE status = $1", status).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCreateGetList(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	if _, err := svc.Create(ctx, ""); !errors.Is(err, tasks.ErrBlankTitle) {
		t.Fatalf("blank title: %v", err)
	}
	first, err := svc.Create(ctx, "first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Create(ctx, "second")
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != model.StatusOpen || first.CompletedAt != nil || first.CreatedAt.IsZero() {
		t.Fatalf("a new task: %+v", first)
	}
	got, err := svc.Get(ctx, first.ID)
	if err != nil || got.Title != "first" {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := svc.Get(ctx, 999); !errors.Is(err, tasks.ErrNotFound) {
		t.Fatalf("get of a missing task: %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != second.ID {
		t.Fatalf("list (newest first): %+v %v", list, err)
	}
}

func TestComplete(t *testing.T) {
	svc, notifier := newService(t)
	ctx := t.Context()
	task, err := svc.Create(ctx, "ship it")
	if err != nil {
		t.Fatal(err)
	}
	done, err := svc.Complete(ctx, task.ID)
	if err != nil || done.Status != model.StatusDone || done.CompletedAt == nil {
		t.Fatalf("complete: %+v %v", done, err)
	}
	if _, err := svc.Complete(ctx, task.ID); !errors.Is(err, tasks.ErrNotOpen) {
		t.Fatalf("completing a done task: %v", err)
	}
	if _, err := svc.Complete(ctx, 999); !errors.Is(err, tasks.ErrNotFound) {
		t.Fatalf("completing a missing task: %v", err)
	}
	// The change queued exactly one job, and nothing was sent yet: the
	// losing calls queued nothing.
	if queued := svc.jobs(t, model.JobQueued); queued != 1 || len(notifier.Calls()) != 0 {
		t.Fatalf("after complete: %d queued jobs and %d notifier calls, want 1 and 0", queued, len(notifier.Calls()))
	}
	if ran := svc.runJobs(t); ran != 1 {
		t.Fatalf("the worker ran %d jobs, want 1", ran)
	}
	if calls := notifier.Calls(); len(calls) != 1 || calls[0] != (notifyfake.Call{TaskID: task.ID, Title: "ship it"}) {
		t.Fatalf("notifier calls: %+v", calls)
	}
	if done := svc.jobs(t, model.JobDone); done != 1 {
		t.Fatalf("%d done jobs, want 1", done)
	}
}

// A notification that fails does not undo or fail the status change: the
// job goes back in the queue to be tried again.
func TestCompleteSurvivesNotifierFailure(t *testing.T) {
	svc, notifier := newService(t)
	notifier.Err = errors.New("mail server is down")
	ctx := t.Context()
	task, err := svc.Create(ctx, "ship it")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Complete(ctx, task.ID); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if ran := svc.runJobs(t); ran != 1 {
		t.Fatalf("the worker ran %d jobs, want 1", ran)
	}
	got, err := svc.Get(ctx, task.ID)
	if err != nil || got.Status != model.StatusDone {
		t.Fatalf("after a failed notification: %+v %v", got, err)
	}
	if queued := svc.jobs(t, model.JobQueued); queued != 1 {
		t.Fatalf("the failed job must wait for its next try; %d queued jobs", queued)
	}
}

// The status change and its job are one transaction: when the job cannot
// be queued, the task stays open.
func TestCompleteRollsBackWithoutItsJob(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	task, err := svc.Create(ctx, "ship it")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.pool.Exec(ctx, "ALTER TABLE jobs RENAME TO jobs_away"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Complete(ctx, task.ID); err == nil {
		t.Fatal("complete must fail when its job cannot be queued")
	}
	got, err := svc.Get(ctx, task.ID)
	if err != nil || got.Status != model.StatusOpen || got.CompletedAt != nil {
		t.Fatalf("the task must still be open: %+v %v", got, err)
	}
}
