// Package flagsfake is the in-memory flags.Flags that tests use.
package flagsfake

import (
	"context"
	"sync"

	"__CRU_GO_MODULE__/internal/flags"
)

// Fake holds which flags are on. It is safe to use from many goroutines.
type Fake struct {
	mu        sync.Mutex
	on        map[flags.Name]bool
	refreshes int
}

var _ flags.Flags = (*Fake)(nil)

// New returns a Fake with the named flags on and every other flag off.
func New(on ...flags.Name) *Fake {
	f := &Fake{on: make(map[flags.Name]bool, len(on))}
	for _, name := range on {
		f.on[name] = true
	}
	return f
}

// Set turns one flag on or off.
func (f *Fake) Set(name flags.Name, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.on[name] = on
}

// Enabled implements flags.Flags.
func (f *Fake) Enabled(name flags.Name) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.on[name]
}

// Ready implements flags.Flags.
func (f *Fake) Ready(context.Context) {}

// Refresh implements flags.Flags and counts the call.
func (f *Fake) Refresh(context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refreshes++
}

// Refreshes is how many times Refresh was called.
func (f *Fake) Refreshes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refreshes
}

// Close implements flags.Flags.
func (f *Fake) Close() {}
