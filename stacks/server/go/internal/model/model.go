// Package model holds the domain types every other package shares: plain
// structs and typed enums. It imports nothing from the app, so the generated
// query code, the services and the views can all use it.
package model

import "time"

// Status is a task's state. Every switch over it names every value (the
// exhaustive linter checks), so adding a value shows each place to update.
type Status string

// The task states. They match the CHECK on tasks.status.
const (
	StatusOpen Status = "open"
	StatusDone Status = "done"
)

// Task is one row of tasks.
type Task struct {
	ID          int64
	Title       string
	Status      Status
	CreatedAt   time.Time
	CompletedAt *time.Time
}

// JobStatus is a background job's state (internal/queue). The values match
// the CHECK on jobs.status.
type JobStatus string

// The job states.
const (
	// JobQueued waits for its run time.
	JobQueued JobStatus = "queued"
	// JobRunning is held by a worker until its lease runs out.
	JobRunning JobStatus = "running"
	// JobDone finished.
	JobDone JobStatus = "done"
	// JobFailed used up every attempt.
	JobFailed JobStatus = "failed"
)
