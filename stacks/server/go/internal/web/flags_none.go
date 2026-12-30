package web

import "__CRU_GO_MODULE__/internal/model"

// Flags is empty: this repo is a port, and a port uses no feature flags
// (AGENTS.md). Unfinished work stays on its branch until it is done.
//
// bin/use-stack keeps this file in a port. A new app gets flags.go instead.
type Flags struct{}

// taskSummary is a new app's example flag, which a port does not have.
func (a *App) taskSummary([]model.Task) string { return "" }
