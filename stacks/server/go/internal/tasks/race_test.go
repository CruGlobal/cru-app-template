package tasks_test

import (
	"errors"
	"testing"

	"__CRU_GO_MODULE__/internal/model"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/testkit"
)

// TestCompleteTwoAtOnce is the two-at-once test for the status change. Every
// status change in the app gets one like it: many callers race for the same
// row, exactly one wins, every loser gets the clean "not open" error, and
// the side effect (the queued notification) happens once.
func TestCompleteTwoAtOnce(t *testing.T) {
	svc, notifier := newService(t)
	ctx := t.Context()
	const racers = 8
	const rounds = 5
	for round := range rounds {
		task, err := svc.Create(ctx, "race")
		if err != nil {
			t.Fatal(err)
		}
		fns := make([]func() error, racers)
		for i := range fns {
			fns[i] = func() error {
				_, err := svc.Complete(ctx, task.ID)
				return err
			}
		}
		errs := testkit.Race(fns...)
		if won := testkit.Winners(errs); won != 1 {
			t.Fatalf("round %d: %d winners, want exactly 1 (%v)", round, won, errs)
		}
		for _, err := range errs {
			if err != nil && !errors.Is(err, tasks.ErrNotOpen) {
				t.Fatalf("round %d: a loser failed with %v, want ErrNotOpen", round, err)
			}
		}
		got, err := svc.Get(ctx, task.ID)
		if err != nil || got.Status != model.StatusDone || got.CompletedAt == nil {
			t.Fatalf("round %d: the task after the race: %+v %v", round, got, err)
		}
	}
	// Only the winners queued a job, so the worker has one per task.
	if ran := svc.runJobs(t); ran != rounds {
		t.Fatalf("the worker ran %d jobs for %d completed tasks", ran, rounds)
	}
	if calls := notifier.Calls(); len(calls) != rounds {
		t.Fatalf("the notifier was called %d times for %d completed tasks", len(calls), rounds)
	}
}
