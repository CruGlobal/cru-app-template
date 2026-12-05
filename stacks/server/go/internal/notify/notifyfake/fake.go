// Package notifyfake is the in-memory notify.Notifier that tests use.
package notifyfake

import (
	"context"
	"sync"

	"__CRU_GO_MODULE__/internal/notify"
)

// Call is one TaskCompleted call the fake saw.
type Call struct {
	TaskID int64
	Title  string
}

// Fake records every call. It is safe to use from many goroutines, which the
// two-at-once tests need. Set Err to make every call fail.
type Fake struct {
	Err error

	mu    sync.Mutex
	calls []Call
}

var _ notify.Notifier = (*Fake)(nil)

// TaskCompleted implements notify.Notifier.
func (f *Fake) TaskCompleted(_ context.Context, taskID int64, title string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, Call{TaskID: taskID, Title: title})
	return f.Err
}

// Calls returns a copy of the calls seen so far, in order.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Call(nil), f.calls...)
}
