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

// taskDef returns the lines of one task in Taskfile.yml, trimmed and joined,
// comments left out.
func taskDef(t *testing.T, taskfile, name string) string {
	t.Helper()
	_, tasks, ok := strings.Cut(taskfile, "\ntasks:\n")
	if !ok {
		t.Fatal("Taskfile.yml has no tasks")
	}
	_, rest, ok := strings.Cut("\n"+tasks, "\n  "+name+":\n")
	if !ok {
		t.Fatalf("Taskfile.yml has no task %q", name)
	}
	var lines []string
	for line := range strings.Lines(rest) {
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "    ") {
			break
		}
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// TestCheckSteps pins the steps of bin/task check and bin/task check-slice,
// their order and the command each one runs.
func TestCheckSteps(t *testing.T) {
	taskfile := read(t, "Taskfile.yml")
	for _, line := range []string{
		"\n  CHECK_STEPS: hooks generate-check lint nilaway test vuln\n",
		"\n  SLICE_STEPS: hooks generate-check lint nilaway test-slice vuln ownership\n",
		"\n  TEST_FLAGS: '-race -count=1{{if .CHECK_TEST_P}} -p {{.CHECK_TEST_P}}{{end}}'\n",
		// Without this a failed command in front of a pipe passes.
		"\nset: [errexit, nounset, pipefail]\n",
	} {
		if !strings.Contains(taskfile, line) {
			t.Errorf("Taskfile.yml must hold the line %q", strings.TrimSpace(line))
		}
	}
	want := map[string][]string{
		"check":          {"scripts/check-run check {{.CHECK_STEPS}}"},
		"check-slice":    {"scripts/check-run check-slice {{.SLICE_STEPS}}"},
		"hooks":          {"scripts/install-hooks"},
		"generate":       {"{{.GO}} tool templ generate -path internal", "{{.TOOL}} sqlc generate"},
		"generate-check": {"scripts/generate-check"},
		"lint":           {"scripts/slot lint {{.TOOL}} golangci-lint run ./..."},
		"nilaway":        {"scripts/slot lint {{.TOOL}} nilaway", "-include-pkgs={{.MODULE}}", "-test=false", "./..."},
		"test":           {"scripts/slot test {{.GO}} test {{.TEST_FLAGS}} ./..."},
		"test-slice":     {"scripts/slice-packages > tmp/check/slice-packages.txt", "scripts/slot test {{.GO}} test {{.TEST_FLAGS}} $pkgs"},
		"ownership":      {"bin/check-ownership {{.AREA}}"},
		"vuln":           {"{{.TOOL}} govulncheck ./..."},
	}
	// Task's own ways to skip a step or to pass one that failed.
	weaker := regexp.MustCompile(`(?m)^(- )?(ignore_error|if|status|sources|generates|platforms|preconditions|prompt):`)
	for name, parts := range want {
		got := taskDef(t, taskfile, name)
		if key := weaker.FindString(got); key != "" {
			t.Errorf("bin/task %s must not use %q: a step of the gate always runs and always counts", name, key)
		}
		at := 0
		for _, part := range parts {
			i := strings.Index(got[at:], part)
			if i < 0 {
				t.Errorf("bin/task %s must run %q (in this order); it is:\n%s", name, part, got)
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

// TestToolsArePinned checks every tool bin/task check runs is a `tool` line
// in a go.mod, so `go tool` runs a pinned version, and that bin/task pins
// Task itself. Nothing is installed by hand.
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
	if !regexp.MustCompile(`(?m)^version=v\d+\.\d+\.\d+$`).MatchString(read(t, "bin/task")) {
		t.Error("bin/task must pin one release of Task, as in version=v3.53.1")
	}
}

// TestCIRunsOnlyCheck pins the workflow bin/use-stack wrote: one job,
// named lint-and-build (a required check in the repo's ruleset), one run
// step, a Postgres service, and CI set so database tests cannot skip.
func TestCIRunsOnlyCheck(t *testing.T) {
	workflow := read(t, ".github/workflows/ci.yml")
	var runs []string
	for _, line := range strings.Split(workflow, "\n") {
		if cmd, ok := strings.CutPrefix(strings.TrimSpace(line), "run: "); ok {
			runs = append(runs, cmd)
		}
		if strings.HasSuffix(strings.TrimSpace(line), "run: |") {
			t.Errorf("ci.yml has a multi-line run step; CI runs `bin/task check` only")
		}
	}
	if !slices.Equal(runs, []string{"bin/task check"}) {
		t.Errorf("ci.yml run steps are %q, want only `bin/task check`", runs)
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
// tree being committed with bin/task check's stamp.
func TestCommitHook(t *testing.T) {
	for _, path := range []string{".githooks/pre-commit", ".githooks/pre-merge-commit", "scripts/check-stamp", "scripts/check-run", "scripts/install-hooks", "scripts/generate-check", "scripts/setting", "bin/task"} {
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
