package opstest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// root is the repo root as seen from this package's directory.
const root = "../.."

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// recipe returns the recipe lines of a Makefile target, joined.
func recipe(t *testing.T, makefile, target string) string {
	t.Helper()
	var lines []string
	in := false
	for _, line := range strings.Split(makefile, "\n") {
		switch {
		case strings.HasPrefix(line, target+":"):
			in = true
		case in && strings.HasPrefix(line, "\t"):
			lines = append(lines, strings.TrimSpace(line))
		case in:
			return strings.Join(lines, "\n")
		}
	}
	if !in {
		t.Fatalf("the Makefile has no target %q", target)
	}
	return strings.Join(lines, "\n")
}

// TestMakeCheckSteps pins the steps of make check and make check-slice,
// their order and the command each one runs.
func TestMakeCheckSteps(t *testing.T) {
	makefile := read(t, "Makefile")
	for _, steps := range []string{
		"CHECK_STEPS := hooks generate-check lint nilaway test vuln\n",
		"SLICE_STEPS := hooks generate-check lint nilaway test-slice vuln ownership\n",
	} {
		if !strings.Contains(makefile, steps) {
			t.Errorf("the Makefile must hold the line %q", strings.TrimSpace(steps))
		}
	}
	want := map[string][]string{
		"check":          {"@MAKE='$(MAKE)' scripts/check-run check $(CHECK_STEPS)"},
		"check-slice":    {"@MAKE='$(MAKE)' scripts/check-run check-slice $(SLICE_STEPS)"},
		"hooks":          {"@scripts/install-hooks"},
		"generate":       {"$(GO) tool templ generate -path internal", "$(TOOL) sqlc generate"},
		"generate-check": {"$(MAKE) --no-print-directory generate >/dev/null;", `if [[ "$$before" != "$$after" ]]; then`, "exit 1;"},
		"lint":           {"scripts/slot lint $(TOOL) golangci-lint run ./..."},
		"nilaway":        {"scripts/slot lint $(TOOL) nilaway", "-include-pkgs=$(MODULE)", "-test=false", "./..."},
		"test":           {"scripts/slot test $(GO) test -race -count=1 $(TEST_FLAGS) ./..."},
		"test-slice":     {"scripts/slice-packages > tmp/check/slice-packages.txt", "scripts/slot test $(GO) test -race -count=1 $(TEST_FLAGS) $$pkgs"},
		"ownership":      {"@bin/check-ownership $(AREA)"},
		"vuln":           {"$(TOOL) govulncheck ./..."},
	}
	for target, parts := range want {
		got := recipe(t, makefile, target)
		at := 0
		for _, part := range parts {
			i := strings.Index(got[at:], part)
			if i < 0 {
				t.Errorf("make %s must run %q (in this order); its recipe is:\n%s", target, part, got)
				break
			}
			at += i + len(part)
		}
	}
}

// TestRequiredLinters pins the linters the owner's rules name.
func TestRequiredLinters(t *testing.T) {
	config := read(t, ".golangci.yml")
	for _, linter := range []string{"errcheck", "errorlint", "gosec", "staticcheck", "exhaustive", "govet", "nolintlint"} {
		if !strings.Contains(config, "\n    - "+linter+"\n") {
			t.Errorf(".golangci.yml must enable %s", linter)
		}
	}
	for _, setting := range []string{"default-signifies-exhaustive: false", "require-explanation: true"} {
		if !strings.Contains(config, setting) {
			t.Errorf(".golangci.yml must keep %q", setting)
		}
	}
}

// TestToolsArePinned checks every tool make check runs is a `tool` line in
// a go.mod, so `go tool` runs a pinned version and nothing is installed by
// hand.
func TestToolsArePinned(t *testing.T) {
	tools := read(t, "tools/go.mod")
	for _, tool := range []string{
		"github.com/golangci/golangci-lint/v2/cmd/golangci-lint",
		"github.com/sqlc-dev/sqlc/cmd/sqlc",
		"go.uber.org/nilaway/cmd/nilaway",
		"golang.org/x/vuln/cmd/govulncheck",
	} {
		if !regexp.MustCompile(`(?m)^\s*(tool\s+)?` + regexp.QuoteMeta(tool) + `$`).MatchString(tools) {
			t.Errorf("tools/go.mod must have a tool line for %s", tool)
		}
	}
	if !regexp.MustCompile(`(?m)^tool github\.com/a-h/templ/cmd/templ$`).MatchString(read(t, "go.mod")) {
		t.Error("go.mod must have `tool github.com/a-h/templ/cmd/templ` (same version as the templ runtime)")
	}
}

// TestCIRunsOnlyMakeCheck pins the workflow bin/use-stack wrote: one job,
// named lint-and-build (a required check in the repo's ruleset), one run
// step, a Postgres service, and CI set so database tests cannot skip.
func TestCIRunsOnlyMakeCheck(t *testing.T) {
	workflow := read(t, ".github/workflows/ci.yml")
	var runs []string
	for _, line := range strings.Split(workflow, "\n") {
		if cmd, ok := strings.CutPrefix(strings.TrimSpace(line), "run: "); ok {
			runs = append(runs, cmd)
		}
		if strings.HasSuffix(strings.TrimSpace(line), "run: |") {
			t.Errorf("ci.yml has a multi-line run step; CI runs `make check` only")
		}
	}
	if !slices.Equal(runs, []string{"make check"}) {
		t.Errorf("ci.yml run steps are %q, want only `make check`", runs)
	}
	for _, want := range []string{
		"\n  lint-and-build:\n    name: lint-and-build\n",
		"\n      postgres:\n",
		"\n      CI: \"1\"\n",
		"TEST_DATABASE_URL: postgres://",
		"\n  pull_request:\n",
		"go-version-file: .tool-versions\n",
	} {
		if !strings.Contains(workflow, want) {
			t.Errorf("ci.yml must hold %q", strings.TrimSpace(want))
		}
	}
	for _, banned := range []string{"continue-on-error", "\n    if:", "\n    needs:"} {
		if strings.Contains(workflow, banned) {
			t.Errorf("ci.yml must not use %q: the check job always runs and always counts", strings.TrimSpace(banned))
		}
	}
}

// TestRequiredCheckNames pins the two checks a new repo's ruleset requires
// by name. A renamed job never reports, and then no pull request can merge.
func TestRequiredCheckNames(t *testing.T) {
	if !strings.Contains(read(t, ".github/workflows/ci.yml"), "\n    name: lint-and-build\n") {
		t.Error("ci.yml's job must be named lint-and-build")
	}
	if !strings.Contains(read(t, ".github/workflows/conventional-commits.yml"), "\n    name: Validate PR Title\n") {
		t.Error("conventional-commits.yml's job must be named Validate PR Title")
	}
}

// TestCommitHook checks the hook files are there, runnable, and compare the
// tree being committed with make check's stamp.
func TestCommitHook(t *testing.T) {
	for _, path := range []string{".githooks/pre-commit", ".githooks/pre-merge-commit", "scripts/check-stamp", "scripts/check-run", "scripts/install-hooks"} {
		info, err := os.Stat(filepath.Join(root, path))
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if info.Mode()&0o111 == 0 {
			t.Errorf("%s is not executable", path)
		}
	}
	hook := read(t, ".githooks/pre-commit")
	for _, want := range []string{`want="$(git write-tree)"`, "check.ok", "exit 1"} {
		if !strings.Contains(hook, want) {
			t.Errorf(".githooks/pre-commit must hold %q", want)
		}
	}
}
