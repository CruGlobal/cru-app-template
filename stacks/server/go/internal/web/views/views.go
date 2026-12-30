// Package views holds the templ components and the typed structs they take.
// A page never gets a map: each one has its own struct, so a missing or
// misspelled field is a compile error. Run `bin/task generate` after editing a
// .templ file; the *_templ.go files are generated and committed.
package views

import (
	"strconv"
	"time"

	"__CRU_GO_MODULE__/internal/model"
)

// FlashKind says how a flash message looks.
type FlashKind string

// The flash kinds.
const (
	FlashNotice FlashKind = "notice"
	FlashAlert  FlashKind = "alert"
)

// Flash is one message shown once on the next page.
type Flash struct {
	Kind    FlashKind `json:"k"`
	Message string    `json:"m"`
}

// Layout is what every page shares.
type Layout struct {
	Title        string
	Flashes      []Flash
	AssetVersion string
	// UserEmail is the signed-in person, shown in the header. Empty on an
	// error page.
	UserEmail string
}

// HomePage is the task list.
type HomePage struct {
	Layout Layout
	Tasks  []model.Task
	// Summary is a line under the heading. Empty shows nothing.
	Summary string
}

// TaskPage is one task.
type TaskPage struct {
	Layout Layout
	Task   model.Task
}

// ErrorPage is the page for a 4xx or 5xx answer.
type ErrorPage struct {
	Layout  Layout
	Status  int
	Message string
}

// TaskPath is the URL of one task's page.
func TaskPath(id int64) string { return "/tasks/" + strconv.FormatInt(id, 10) }

// CompletePath is the URL the "mark done" form posts to.
func CompletePath(id int64) string { return TaskPath(id) + "/complete" }

// StatusLabel is the word a person reads for a status.
func StatusLabel(s model.Status) string {
	switch s {
	case model.StatusOpen:
		return "Open"
	case model.StatusDone:
		return "Done"
	}
	return string(s)
}

func flashClass(k FlashKind) string {
	switch k {
	case FlashNotice:
		return "flash flash-notice"
	case FlashAlert:
		return "flash flash-alert"
	}
	return "flash"
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") }

func machineStamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }
