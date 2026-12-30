package web

import (
	"strconv"

	"__CRU_GO_MODULE__/internal/flags"
	"__CRU_GO_MODULE__/internal/model"
)

// Flags is what handlers read feature flags from: internal/flags in the app,
// internal/flags/flagsfake in tests. A nil Deps.Flags reads every flag off.
//
// bin/use-stack keeps this file in a new app. A port, which uses no flags,
// gets flags_none.go instead.
type Flags interface {
	Enabled(name flags.Name) bool
}

// flagOn reports whether a flag is on.
func (a *App) flagOn(name flags.Name) bool {
	return a.flags != nil && a.flags.Enabled(name)
}

// taskSummary is the example flag at work. With flags.ExampleTaskSummary
// off, the home page is as it was; with it on, it also says how many tasks
// are open. New work starts dark like this: read the flag where the new
// code starts, keep the old behavior when it is off, and test both sides
// (flags_test.go).
func (a *App) taskSummary(list []model.Task) string {
	if !a.flagOn(flags.ExampleTaskSummary) {
		return ""
	}
	open := 0
	for _, t := range list {
		if t.Status == model.StatusOpen {
			open++
		}
	}
	return strconv.Itoa(open) + " open"
}
