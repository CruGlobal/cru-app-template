package opstest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The two depguard rules for the flag client, as .golangci.yml names them.
// A new app keeps the first and a port the second.
const (
	newAppFlagRule = "\n        flag-client:\n"
	portFlagRule   = "\n        no-flags-in-a-port:\n"
)

// TestModeAgrees: the repo is a new app or a port, set once when the stack
// was activated. .cru-mode says which, for tools, and line 3 of AGENTS.md
// says the same, for agents. The lint rule, the flag client and the port's
// docs follow the mode: a new app has the flag client and lets only
// internal/flags import it; a port has none, and the linter refuses it.
// docs/port/finishing.md is how a finished port switches, and this test
// fails until every step is done.
func TestModeAgrees(t *testing.T) {
	mode := strings.TrimSpace(read(t, ".cru-mode"))
	lines := strings.Split(read(t, "AGENTS.md"), "\n")
	if len(lines) < 3 || !strings.Contains(lines[2], "(`.cru-mode` says `"+mode+"`)") {
		t.Errorf(".cru-mode says %q, but line 3 of AGENTS.md does not name it the same way", mode)
	}

	lint := read(t, ".golangci.yml")
	goMod := read(t, "go.mod")
	module := strings.TrimPrefix(strings.SplitN(goMod, "\n", 2)[0], "module ")
	requiresClient := regexp.MustCompile(`(?m)^\s*github\.com/CruGlobal/cru-flags v`).MatchString(goMod)
	if !strings.Contains(lint, "\n    - depguard\n") {
		t.Error(".golangci.yml must enable depguard (the flag client rule)")
	}

	switch mode {
	case "new":
		if !strings.Contains(lint, newAppFlagRule) || strings.Contains(lint, portFlagRule) {
			t.Error("a new app's .golangci.yml must have the flag-client depguard rule, and not the port's")
		}
		if !strings.Contains(lint, `"!**/internal/flags/*.go"`) || !strings.Contains(lint, "pkg: github.com/CruGlobal/cru-flags") {
			t.Error("the flag-client rule must deny github.com/CruGlobal/cru-flags everywhere but internal/flags")
		}
		if !requiresClient {
			t.Error("a new app's go.mod must require github.com/CruGlobal/cru-flags")
		}
		for _, f := range []string{"internal/flags/flags.go", "internal/config/config_flags.go", "cmd/server/flags.go", "internal/web/flags.go"} {
			mustExist(t, f, true)
		}
		for _, f := range []string{"cmd/server/flags_none.go", "internal/web/flags_none.go", "docs/port"} {
			mustExist(t, f, false)
		}
	case "port":
		if !strings.Contains(lint, portFlagRule) || strings.Contains(lint, newAppFlagRule) {
			t.Error("a port's .golangci.yml must have the no-flags-in-a-port depguard rule, and not the new app's")
		}
		for _, pkg := range []string{"github.com/CruGlobal/cru-flags", module + "/internal/flags"} {
			if !strings.Contains(lint, "pkg: "+pkg+"\n") {
				t.Errorf("the no-flags-in-a-port rule must deny %s", pkg)
			}
		}
		if requiresClient {
			t.Error("a port's go.mod must not require github.com/CruGlobal/cru-flags")
		}
		for _, f := range []string{"internal/flags", "internal/config/config_flags.go", "cmd/server/flags.go", "internal/web/flags.go"} {
			mustExist(t, f, false)
		}
		for _, f := range []string{"cmd/server/flags_none.go", "internal/web/flags_none.go", "docs/port/README.md", "docs/port/finishing.md"} {
			mustExist(t, f, true)
		}
	default:
		t.Fatalf(".cru-mode must say new or port, not %q", mode)
	}
}

func mustExist(t *testing.T, path string, want bool) {
	t.Helper()
	_, err := os.Stat(filepath.Join(root, path))
	switch {
	case want && err != nil:
		t.Errorf("%s must be in this repo for its mode: %v", path, err)
	case !want && err == nil:
		t.Errorf("%s must not be in this repo for its mode", path)
	}
}
