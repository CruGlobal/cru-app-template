// Package queue is a small job queue kept in Postgres: the jobs table, in
// the same database as everything else.
//
// Enqueue adds a job. Give it the caller's transaction and the job exists
// only if that transaction commits, so "change a row and queue the follow-up
// work" is one all-or-nothing step (see tasks.Complete).
//
// A Worker takes jobs with FOR UPDATE SKIP LOCKED, so many workers can run
// at once and each job goes to exactly one of them. A job whose handler
// returns an error is tried again later, with a longer wait each time, up to
// its attempt limit; then it is marked failed and kept for a person to look
// at. A worker that dies in the middle of a job loses its lease, and another
// worker takes the job again. That means a handler can run more than once
// for one job: write handlers so that doing the work twice is harmless.
//
// It is small on purpose. docs/queue.md lists what it leaves out.
package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"__CRU_GO_MODULE__/internal/db/sqlcdb"
	"__CRU_GO_MODULE__/internal/model"
)

// DefaultMaxAttempts is how many times a job is tried unless Enqueue says
// otherwise.
const DefaultMaxAttempts = 5

// Kind names what a job does. Each kind has one handler. Declare kinds as
// constants next to the code that enqueues them.
type Kind string

// Job is one row of jobs.
type Job struct {
	ID   int64
	Kind Kind
	// Payload is the JSON the job was enqueued with.
	Payload json.RawMessage
	Status  model.JobStatus
	// Attempts counts the tries so far, the running one included.
	Attempts    int
	MaxAttempts int
	// RunAt is the earliest time a worker may take the job.
	RunAt time.Time
	// LastError is the text of the newest failure, "" when there was none.
	LastError string
}

// Option changes how one job is enqueued.
type Option func(*sqlcdb.EnqueueJobParams)

// After makes the job wait at least d before a worker may take it.
func After(d time.Duration) Option {
	return func(p *sqlcdb.EnqueueJobParams) { p.DelaySeconds = d.Seconds() }
}

// MaxAttempts sets how many times the job is tried before it is marked
// failed. The default is DefaultMaxAttempts.
func MaxAttempts(n int) Option {
	return func(p *sqlcdb.EnqueueJobParams) { p.MaxAttempts = int32(min(max(n, 1), 1000)) }
}

// Enqueue adds a job and returns its id. payload is any value that encodes
// to JSON; the handler gets the same JSON back.
//
// db is the pool, or the caller's transaction. In a transaction the job
// commits or rolls back with the rest of the caller's work, and no worker
// sees it before the commit.
func Enqueue(ctx context.Context, db sqlcdb.DBTX, kind Kind, payload any, opts ...Option) (int64, error) {
	if kind == "" {
		return 0, errors.New("queue: enqueue: the kind is empty")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("queue: enqueue %s: encode the payload: %w", kind, err)
	}
	params := sqlcdb.EnqueueJobParams{Kind: string(kind), Payload: raw, MaxAttempts: DefaultMaxAttempts}
	for _, opt := range opts {
		opt(&params)
	}
	id, err := sqlcdb.New(db).EnqueueJob(ctx, params)
	if err != nil {
		return 0, fmt.Errorf("queue: enqueue %s: %w", kind, err)
	}
	return id, nil
}

// ErrNotFound means no job has that id.
var ErrNotFound = errors.New("queue: job not found")

// Get returns one job, or ErrNotFound. Tests and support tools use it.
func Get(ctx context.Context, db sqlcdb.DBTX, id int64) (Job, error) {
	row, err := sqlcdb.New(db).GetJob(ctx, id)
	if err != nil {
		if isNoRows(err) {
			return Job{}, ErrNotFound
		}
		return Job{}, fmt.Errorf("queue: get %d: %w", id, err)
	}
	return fromRow(row), nil
}

func fromRow(r sqlcdb.Job) Job {
	return Job{
		ID:          r.ID,
		Kind:        Kind(r.Kind),
		Payload:     r.Payload,
		Status:      r.Status,
		Attempts:    int(r.Attempts),
		MaxAttempts: int(r.MaxAttempts),
		RunAt:       r.RunAt,
		LastError:   r.LastError,
	}
}
