package tasks_test

import (
	"errors"
	"testing"

	"__CRU_GO_MODULE__/internal/model"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/testkit"
)

// newService is a service on a fresh database.
func newService(t *testing.T) *tasks.Service {
	t.Helper()
	return tasks.New(testkit.NewDB(t).Pool)
}

func TestCreateGetList(t *testing.T) {
	svc := newService(t)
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
	svc := newService(t)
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
}
