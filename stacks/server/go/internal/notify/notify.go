// Package notify is the app's one outside system, kept as the pattern to
// copy: an interface the app calls, a real client behind it, and a fake in
// notifyfake that tests use. Every outside system (mail, a bank, a
// directory, a data warehouse) gets the same three pieces, and no test ever
// reaches the real one.
package notify

import (
	"context"
	"log/slog"
)

// Notifier tells people outside the app that something happened.
type Notifier interface {
	// TaskCompleted is called after a task moves to done, by the queue
	// worker. A failed call is tried again, so on rare occasions the same
	// task arrives twice.
	TaskCompleted(ctx context.Context, taskID int64, title string) error
}

// Log is the stand-in real Notifier: it writes a log line. An app replaces
// it with the client for the real outside system (a port: whatever the old
// app called).
type Log struct {
	Logger *slog.Logger
}

// TaskCompleted implements Notifier.
func (l Log) TaskCompleted(ctx context.Context, taskID int64, title string) error {
	l.Logger.InfoContext(ctx, "task completed", "task_id", taskID, "title", title)
	return nil
}
