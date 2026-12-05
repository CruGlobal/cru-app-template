// Package errreporttest holds the fake errreport.Reporter for tests. It
// records what it was given and sends nothing.
package errreporttest

import (
	"context"
	"sync"

	"__CRU_GO_MODULE__/internal/errreport"
)

// Report is one call to Error or Panic.
type Report struct {
	// Err is what Error was given; nil for a panic.
	Err error
	// Panic is what Panic was given; nil for an error.
	Panic any
	// Request and Job are what the context carried.
	Request    errreport.Request
	HasRequest bool
	Job        errreport.Job
	HasJob     bool
}

// Recorder is a Reporter that keeps every report in memory.
type Recorder struct {
	mu      sync.Mutex
	reports []Report
	closed  int
}

var _ errreport.Reporter = (*Recorder)(nil)

// Error records err.
func (r *Recorder) Error(ctx context.Context, err error) {
	if err == nil {
		return
	}
	r.add(ctx, Report{Err: err})
}

// Panic records value.
func (r *Recorder) Panic(ctx context.Context, value any) { r.add(ctx, Report{Panic: value}) }

// Close counts the calls.
func (r *Recorder) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed++
}

// Reports returns a copy of what was recorded, oldest first.
func (r *Recorder) Reports() []Report {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Report(nil), r.reports...)
}

// Closed returns how many times Close was called.
func (r *Recorder) Closed() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closed
}

func (r *Recorder) add(ctx context.Context, rep Report) {
	rep.Request, rep.HasRequest = errreport.RequestFrom(ctx)
	rep.Job, rep.HasJob = errreport.JobFrom(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reports = append(r.reports, rep)
}
