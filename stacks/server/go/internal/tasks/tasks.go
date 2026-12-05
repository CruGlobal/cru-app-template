// Package tasks is the example app's one piece of business logic: a list of
// tasks and one status change (open to done). It shows the shape each area
// of an app repeats: a service over the typed queries, sentinel errors the
// web layer maps to pages, and a status change that stays right when two
// requests make it at once.
package tasks

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"__CRU_GO_MODULE__/internal/db/sqlcdb"
	"__CRU_GO_MODULE__/internal/model"
)

// DB is what the service needs from the database: queries, and a
// transaction for a change that must land together with what it causes.
// The pool is one.
type DB interface {
	sqlcdb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// The errors callers check with errors.Is.
var (
	// ErrNotFound means no task has that id.
	ErrNotFound = errors.New("tasks: not found")
	// ErrNotOpen means the task was already done, for example because
	// another request finished it first.
	ErrNotOpen = errors.New("tasks: not open")
	// ErrBlankTitle means the title was empty.
	ErrBlankTitle = errors.New("tasks: title is blank")
)

// Service reads and changes tasks.
type Service struct {
	db DB
	q  *sqlcdb.Queries
}

// New builds a Service on db (the pool).
func New(db DB) *Service {
	return &Service{db: db, q: sqlcdb.New(db)}
}

// List returns every task, newest first.
func (s *Service) List(ctx context.Context) ([]model.Task, error) {
	rows, err := s.q.ListTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("tasks: list: %w", err)
	}
	out := make([]model.Task, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out, nil
}

// Get returns one task, or ErrNotFound.
func (s *Service) Get(ctx context.Context, id int64) (model.Task, error) {
	row, err := s.q.GetTask(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Task{}, ErrNotFound
	}
	if err != nil {
		return model.Task{}, fmt.Errorf("tasks: get %d: %w", id, err)
	}
	return fromRow(row), nil
}

// Create adds an open task.
func (s *Service) Create(ctx context.Context, title string) (model.Task, error) {
	if title == "" {
		return model.Task{}, ErrBlankTitle
	}
	row, err := s.q.CreateTask(ctx, title)
	if err != nil {
		return model.Task{}, fmt.Errorf("tasks: create: %w", err)
	}
	return fromRow(row), nil
}

// Complete moves a task from open to done. When two calls race for the same
// task exactly one returns the task; the other returns ErrNotOpen and
// changes nothing. Anything the change causes belongs in the same
// transaction, so it happens exactly when the change does.
func (s *Service) Complete(ctx context.Context, id int64) (model.Task, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return model.Task{}, fmt.Errorf("tasks: complete %d: %w", id, err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := s.q.WithTx(tx)

	row, err := q.CompleteTask(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		// No row came back: the task is missing, or it is not open.
		if _, getErr := q.GetTask(ctx, id); errors.Is(getErr, pgx.ErrNoRows) {
			return model.Task{}, ErrNotFound
		} else if getErr != nil {
			return model.Task{}, fmt.Errorf("tasks: complete %d: %w", id, getErr)
		}
		return model.Task{}, ErrNotOpen
	}
	if err != nil {
		return model.Task{}, fmt.Errorf("tasks: complete %d: %w", id, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return model.Task{}, fmt.Errorf("tasks: complete %d: %w", id, err)
	}
	return fromRow(row), nil
}

func fromRow(r sqlcdb.Task) model.Task {
	return model.Task{ID: r.ID, Title: r.Title, Status: r.Status, CreatedAt: r.CreatedAt, CompletedAt: r.CompletedAt}
}
