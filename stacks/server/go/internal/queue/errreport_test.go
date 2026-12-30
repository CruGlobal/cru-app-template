package queue_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"__CRU_GO_MODULE__/internal/errreport"
	"__CRU_GO_MODULE__/internal/errreport/errreporttest"
	"__CRU_GO_MODULE__/internal/queue"
	"__CRU_GO_MODULE__/internal/testkit"
)

// TestFailedJobIsReported: a job that fails for good is reported once, with
// the job attached; the retries before it are not.
func TestFailedJobIsReported(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	rec := &errreporttest.Recorder{}
	w := newWorker(t, pool, queue.Options{Backoff: noWait, Report: rec}, func(context.Context, queue.Job) error {
		return errors.New("still down")
	})
	id := enqueue(t, pool, queue.MaxAttempts(3))
	if n, err := w.Drain(t.Context()); err != nil || n != 3 {
		t.Fatalf("drain ran %d attempts (%v), want 3", n, err)
	}
	reports := rec.Reports()
	if len(reports) != 1 {
		t.Fatalf("%d reports, want 1: %+v", len(reports), reports)
	}
	want := errreport.Job{Kind: string(kindEcho), ID: id, Attempts: 3}
	if r := reports[0]; r.Err == nil || r.Err.Error() != "still down" || !r.HasJob || r.Job != want {
		t.Fatalf("report: %+v, want the error with job %+v", r, want)
	}
}

// TestPanicIsReported: a panic in a handler is reported on the attempt it
// happens, with the panic's value and stack, even when the job will retry.
func TestPanicIsReported(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	rec := &errreporttest.Recorder{}
	w := newWorker(t, pool, queue.Options{Backoff: noWait, Report: rec}, func(context.Context, queue.Job) error { panic("boom") })
	id := enqueue(t, pool, queue.MaxAttempts(2))
	if n, err := w.Drain(t.Context()); err != nil || n != 2 {
		t.Fatalf("drain ran %d attempts (%v), want 2", n, err)
	}
	reports := rec.Reports()
	if len(reports) != 2 {
		t.Fatalf("%d reports, want one per panicking attempt: %+v", len(reports), reports)
	}
	for i, r := range reports {
		var pe *errreport.PanicError
		if !errors.As(r.Err, &pe) || pe.Value != "boom" || len(pe.Stack()) == 0 || !strings.Contains(r.Err.Error(), "panic in the handler: boom") {
			t.Errorf("report %d: %+v", i, r)
		}
		if want := (errreport.Job{Kind: string(kindEcho), ID: id, Attempts: i + 1}); r.Job != want {
			t.Errorf("report %d job %+v, want %+v", i, r.Job, want)
		}
	}
}

// TestLeaseRunOutIsReported: when the lease runs out on the last allowed
// attempt, the worker that takes the job over marks it failed and reports
// it once, with the job attached.
func TestLeaseRunOutIsReported(t *testing.T) {
	pool := testkit.NewDB(t).Pool
	started, release := make(chan struct{}), make(chan struct{})
	stuck := newWorker(t, pool, queue.Options{Lease: 200 * time.Millisecond}, func(context.Context, queue.Job) error {
		close(started)
		<-release
		return nil
	})
	rec := &errreporttest.Recorder{}
	healthy := newWorker(t, pool, queue.Options{Report: rec}, func(context.Context, queue.Job) error {
		t.Error("the job ran again")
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
	reports := rec.Reports()
	if len(reports) != 1 {
		t.Fatalf("%d reports, want 1: %+v", len(reports), reports)
	}
	want := errreport.Job{Kind: string(kindEcho), ID: id, Attempts: 2}
	if r := reports[0]; r.Err == nil || !strings.Contains(r.Err.Error(), "never finished") || !r.HasJob || r.Job != want {
		t.Fatalf("report: %+v, want a never-finished error with job %+v", r, want)
	}
}
