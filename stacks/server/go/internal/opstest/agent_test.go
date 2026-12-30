package opstest

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The agent tooling: scripts/check-run (bin/task check and bin/task check-slice),
// scripts/slot, scripts/slice-packages, scripts/changed-files,
// scripts/wait-check, bin/worktree, bin/check-ownership and bin/train. Each
// test copies the scripts it needs into a fake repo in a temp folder and
// runs them there, with a small Taskfile standing in for the real steps.

// fakeRepo makes a git repo on branch main at <temp>/repo holding copies of
// the named repo files (modes kept) and the extra files given, all
// committed. The sibling <temp>/repo.wt is where worktrees go.
func fakeRepo(t *testing.T, copies []string, extra map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	for _, path := range copies {
		src := filepath.Join(root, path)
		info, err := os.Stat(src)
		if err != nil {
			t.Fatal(err)
		}
		write(t, dir, path, read(t, path), info.Mode().Perm())
	}
	for path, content := range extra {
		write(t, dir, path, content, 0o644)
	}
	sh(t, dir, nil, "git", "init", "-q", "-b", "main")
	commitAll(t, dir, "initial")
	return dir
}

func write(t *testing.T, dir, path, content string, mode os.FileMode) {
	t.Helper()
	full := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func commitAll(t *testing.T, dir, message string) {
	t.Helper()
	sh(t, dir, nil, "git", "add", "-A")
	sh(t, dir, nil, "git", "commit", "-q", "--no-verify", "-m", message)
}

// toolEnv is the environment for git, Task and the scripts in a fake repo:
// no global git config, a fixed identity, the slots in a temp folder, and
// nothing from the bin/task check this test runs inside (CI, the train, the
// worktree's own settings).
func toolEnv(t *testing.T, extra []string) []string {
	t.Helper()
	drop := map[string]bool{
		"CI": true, "CHECK_TRAIN": true, "CHECK_SLOT": true, "CHECK_SLOT_STATE": true, "CHECK_BASE": true,
		"GITHUB_ACTIONS": true, "GO": true, "AREA": true, "TEST_DB_PREFIX": true, "DATABASE_URL": true, "PORT": true, "DB_PORT": true, "CHECK_TEST_P": true,
		"GIT_DIR": true, "GIT_WORK_TREE": true, "GIT_INDEX_FILE": true,
		"WAIT_CHECK_HEARTBEAT": true, "WAIT_CHECK_LIMIT": true,
	}
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if !drop[key] {
			env = append(env, kv)
		}
	}
	env = append(env,
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		"CHECK_SLOT_DIR="+filepath.Join(t.TempDir(), "slots"),
	)
	return append(env, extra...)
}

// run runs a command in dir and returns its combined output and error.
func run(t *testing.T, dir string, extra []string, name string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	cmd.Env = toolEnv(t, extra)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// sh is run that fails the test on an error.
func sh(t *testing.T, dir string, extra []string, name string, args ...string) string {
	t.Helper()
	out, err := run(t, dir, extra, name, args...)
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return out
}

func lastLine(out string) string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	return lines[len(lines)-1]
}

// taskError is the line Task adds after a command fails.
var taskError = regexp.MustCompile(`^task: Failed to run task `)

// gateLine is the gate's own last line: the last line of the output once
// Task's own lines after a failure are left out.
func gateLine(out string) string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	for len(lines) > 1 && taskError.MatchString(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	return lines[len(lines)-1]
}

// script is the absolute path of a script of this repo.
func script(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err != nil {
		return -1
	}
	return 0
}

// The fake steps: one, two (fails while FAIL exists) and three, plus slice,
// which writes the package count bin/task check-slice reports.
const checkTaskfile = `version: '3'
silent: true
tasks:
  check: scripts/check-run check one two three
  check-slice: scripts/check-run check-slice one slice three
  one: echo one ran
  two: echo two ran; test ! -e FAIL
  three: echo three ran
  slice: "mkdir -p tmp/check; echo '# slice-packages: 2 of 7 packages' > tmp/check/slice-packages.txt"
`

func checkRepo(t *testing.T) string {
	t.Helper()
	return fakeRepo(t,
		[]string{"bin/task", "scripts/check-run", "scripts/check-stamp", ".githooks/pre-commit", ".githooks/pre-merge-commit"},
		map[string]string{"Taskfile.yml": checkTaskfile, ".gitignore": "tmp/\n.env.development\n"})
}

// TestCheckRunsEveryStep: bin/task check runs every step even after one fails,
// keeps a log and a time per step, ends with one last line, and stamps the
// tree only when every step passed, so the commit hook lets exactly that
// tree through.
func TestCheckRunsEveryStep(t *testing.T) {
	repo := checkRepo(t)
	write(t, repo, "FAIL", "x\n", 0o644)

	out, err := run(t, repo, nil, "bin/task", "check")
	if err == nil {
		t.Fatalf("bin/task check passed with a failing step:\n%s", out)
	}
	for _, want := range []string{"one ran", "two ran", "three ran", "== bin/task two: fail"} {
		if !strings.Contains(out, want) {
			t.Errorf("bin/task check output lacks %q:\n%s", want, out)
		}
	}
	if line := gateLine(out); !regexp.MustCompile(`^bin/task check: FAILED: two \(\d+s; logs in tmp/check/\)$`).MatchString(line) {
		t.Errorf("last line on failure is %q", line)
	}
	times, err := os.ReadFile(filepath.Join(repo, "tmp/check/times.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?s)^one\tok\t\d+\ntwo\tfail\t\d+\nthree\tok\t\d+\n$`).Match(times) {
		t.Errorf("tmp/check/times.tsv is %q", times)
	}
	if log, err := os.ReadFile(filepath.Join(repo, "tmp/check/two.log")); err != nil || !strings.Contains(string(log), "two ran") {
		t.Errorf("tmp/check/two.log should hold the step's output (%v): %q", err, log)
	}
	if _, err := os.Stat(filepath.Join(repo, ".git/check.ok")); err == nil {
		t.Error("a failed bin/task check left a stamp")
	}

	if err := os.Remove(filepath.Join(repo, "FAIL")); err != nil {
		t.Fatal(err)
	}
	write(t, repo, "new.txt", "new\n", 0o644)
	out, err = run(t, repo, nil, "bin/task", "check")
	if err != nil {
		t.Fatalf("bin/task check: %v\n%s", err, out)
	}
	if line := lastLine(out); !regexp.MustCompile(`^bin/task check: all steps passed \((\d+m)?\d+s\)$`).MatchString(line) {
		t.Errorf("last line on success is %q", line)
	}
	sh(t, repo, nil, "git", "add", "-A")
	if out, err := run(t, repo, nil, "git", "-c", "core.hooksPath=.githooks", "commit", "-q", "-m", "checked"); err != nil {
		t.Errorf("the hook refused the tree bin/task check passed on: %v\n%s", err, out)
	}
	write(t, repo, "new.txt", "changed after the check\n", 0o644)
	sh(t, repo, nil, "git", "add", "-A")
	if _, err := run(t, repo, nil, "git", "-c", "core.hooksPath=.githooks", "commit", "-q", "-m", "unchecked"); err == nil {
		t.Error("the hook let through a tree bin/task check never passed on")
	}
}

// TestCheckSlice: bin/task check-slice reports how many packages it tested in
// its last line, and refuses under CI and in the train, which run the full
// bin/task check.
func TestCheckSlice(t *testing.T) {
	repo := checkRepo(t)
	out, err := run(t, repo, nil, "bin/task", "check-slice")
	if err != nil {
		t.Fatalf("bin/task check-slice: %v\n%s", err, out)
	}
	if line := lastLine(out); !regexp.MustCompile(`^bin/task check-slice: all steps passed \((\d+m)?\d+s; tests of 2 of 7 packages\)$`).MatchString(line) {
		t.Errorf("last line is %q", line)
	}
	if _, err := os.Stat(filepath.Join(repo, ".git/check.ok")); err != nil {
		t.Errorf("bin/task check-slice wrote no stamp: %v", err)
	}
	for _, env := range []string{"CI=1", "CHECK_TRAIN=1"} {
		out, err := run(t, repo, []string{env}, "bin/task", "check-slice")
		if err == nil || !strings.Contains(out, "bin/task check-slice: refused under CI and in the train") || strings.Contains(out, "one ran") {
			t.Errorf("bin/task check-slice with %s should refuse before any step (%v):\n%s", env, err, out)
		}
	}
}

// TestOneCheckPerWorktree: a second check in the same worktree stops at
// once and names the first; a lock left by a dead check is taken over.
func TestOneCheckPerWorktree(t *testing.T) {
	repo := checkRepo(t)
	lock := filepath.Join(repo, ".git/check.lock")
	write(t, lock, "pid", strconv.Itoa(os.Getpid())+"\n", 0o644)
	out, err := run(t, repo, nil, "bin/task", "check")
	if err == nil || !strings.Contains(out, "another check is running in this worktree (pid "+strconv.Itoa(os.Getpid())+")") || strings.Contains(out, "one ran") {
		t.Errorf("a second check should stop before any step (%v):\n%s", err, out)
	}

	gone := exec.CommandContext(t.Context(), "true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	write(t, lock, "pid", strconv.Itoa(gone.Process.Pid)+"\n", 0o644)
	out, err = run(t, repo, nil, "bin/task", "check")
	if err != nil || !strings.Contains(out, "taking over a stale check lock") {
		t.Errorf("a stale lock should be taken over (%v):\n%s", err, out)
	}
	if _, err := os.Stat(lock); err == nil {
		t.Error("bin/task check left its lock behind")
	}
}

// TestGenerateCheck runs the repo's own generate-check with a stand-in for
// go: a generator that fails must fail the step, and so must stale generated
// code.
func TestGenerateCheck(t *testing.T) {
	fakeGo := `#!/usr/bin/env bash
case "$*" in
  *"${FAKE_FAIL:-no such command}"*) echo "$FAKE_FAIL: broken" >&2; exit 1 ;;
  *"${FAKE_STALE:-no such command}"*) echo "// new" >> internal/web/views/home_templ.go ;;
esac
`
	for _, tc := range []struct {
		name, env, want string
		ok              bool
	}{
		{"up to date", "FAKE_FAIL=", "generated code is up to date", true},
		{"templ fails", "FAKE_FAIL=templ generate", "templ generate: broken", false},
		{"sqlc fails", "FAKE_FAIL=sqlc generate", "sqlc generate: broken", false},
		{"stale", "FAKE_STALE=templ generate", "generated code was stale", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := fakeRepo(t, []string{"bin/task", "Taskfile.yml", "scripts/setting", "scripts/generate-check"},
				map[string]string{"internal/web/views/home_templ.go": "package views\n"})
			write(t, repo, "fake-go", fakeGo, 0o755)
			out, err := run(t, repo, []string{tc.env, "GO=./fake-go"}, "bin/task", "generate-check")
			if (err == nil) != tc.ok || !strings.Contains(out, tc.want) {
				t.Errorf("bin/task generate-check: %v, want ok=%v and %q:\n%s", err, tc.ok, tc.want, out)
			}
			if !tc.ok && strings.Contains(out, "generated code is up to date") {
				t.Errorf("a failed generate-check says the code is up to date:\n%s", out)
			}
		})
	}
}

// TestSetting: a local setting comes from .env.development, then from the
// environment, then from the default, so a worktree's own settings win over
// whatever the shell holds.
func TestSetting(t *testing.T) {
	repo := fakeRepo(t, []string{"scripts/setting"}, map[string]string{
		".env.development": "PORT=8101\nMY_PORT=1\n# PORT=9\nTMPDIR=/first\nTMPDIR=/last\nPG_URL = \"postgres://app@localhost/app?a=b\" \nAREA=\n",
	})
	shell := []string{"PORT=8080", "TMPDIR=/shell", "AREA=web", "IMAGE=mine:dev"}
	for _, tc := range []struct{ name, fallback, want string }{
		{"PORT", "8080", "8101"},
		{"TMPDIR", "/tmp", "/last"},
		{"PG_URL", "", "postgres://app@localhost/app?a=b"},
		{"AREA", "", "web"},
		{"IMAGE", "app:dev", "mine:dev"},
		{"DB_PORT", "54329", "54329"},
		{"CHECK_TEST_P", "", ""},
	} {
		if got := strings.TrimSuffix(sh(t, repo, shell, "scripts/setting", tc.name, tc.fallback), "\n"); got != tc.want {
			t.Errorf("scripts/setting %s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if err := os.Remove(filepath.Join(repo, ".env.development")); err != nil {
		t.Fatal(err)
	}
	if got := sh(t, repo, shell, "scripts/setting", "PORT", "1"); got != "8080\n" {
		t.Errorf("with no .env.development the environment counts: %q", got)
	}
}

// TestSlicePackages: a changed path counts for the nearest package above
// it, and any other path stands for internal/opstest.
func TestSlicePackages(t *testing.T) {
	table := `example.com/app .
example.com/app/cmd/server cmd/server
example.com/app/internal/db internal/db
example.com/app/internal/opstest internal/opstest
example.com/app/internal/web internal/web
example.com/app/internal/web/views internal/web/views
--
`
	for _, tc := range []struct{ name, changed, want string }{
		{"nothing changed", "", "# slice-packages: 0 of 6 packages\n"},
		{"code and files of packages", "internal/web/handlers.go\ninternal/db/queries/tasks.sql\ninternal/web/views/home.templ\nmain.go\n",
			"# slice-packages: 4 of 6 packages\nexample.com/app\nexample.com/app/internal/db\nexample.com/app/internal/web\nexample.com/app/internal/web/views\n"},
		{"repo files", "Taskfile.yml\nscripts/slot\ndocs/notes/web/2026-12-05-login.md\ngo.mod\n",
			"# slice-packages: 1 of 6 packages\nexample.com/app/internal/opstest\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), script(t, "scripts/slice-packages"), "--stdin")
			cmd.Stdin = strings.NewReader(table + tc.changed)
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != tc.want {
				t.Errorf("got\n%s\nwant\n%s", out, tc.want)
			}
		})
	}
}

// TestChangedFiles: the paths that differ from main, committed or not,
// untracked too, ignored files left out.
func TestChangedFiles(t *testing.T) {
	repo := fakeRepo(t, []string{"scripts/changed-files"}, map[string]string{
		".gitignore": "tmp/\n", "keep.txt": "k\n", "gone.txt": "g\n", "staged.txt": "s\n", "edited.txt": "e\n",
	})
	sh(t, repo, nil, "git", "switch", "-q", "-c", "work")
	write(t, repo, "committed.txt", "c\n", 0o644)
	commitAll(t, repo, "work")
	sh(t, repo, nil, "git", "rm", "-q", "gone.txt")
	write(t, repo, "staged.txt", "s2\n", 0o644)
	sh(t, repo, nil, "git", "add", "staged.txt")
	write(t, repo, "edited.txt", "e2\n", 0o644)
	write(t, repo, "untracked.txt", "u\n", 0o644)
	write(t, repo, "tmp/ignored.txt", "i\n", 0o644)
	got := sh(t, repo, nil, "scripts/changed-files")
	if want := "committed.txt\nedited.txt\ngone.txt\nstaged.txt\nuntracked.txt\n"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// TestSlots: slot 0 is the train's, others share the rest and wait for a
// free one, a lint slot gets its own TMPDIR, and a bad size is refused.
func TestSlots(t *testing.T) {
	if _, err := exec.LookPath("flock"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("flock is needed for the slots under CI")
		}
		t.Skip("no flock here; scripts/slot runs commands without a slot")
	}
	dir := t.TempDir()
	slots := filepath.Join(dir, "slots")
	slot := script(t, "scripts/slot")
	env := []string{"CHECK_SLOT_DIR=" + slots, "CHECK_TEST_SLOTS=2", "CHECK_LINT_SLOTS=2"}
	say := []string{"sh", "-c", `echo "$CHECK_SLOT $TMPDIR"`}

	if got := sh(t, dir, env, slot, append([]string{"test"}, say...)...); !strings.HasPrefix(got, "test-1 ") {
		t.Errorf("an agent's test slot: %q", got)
	}
	if got := sh(t, dir, append(env, "CHECK_TRAIN=1"), slot, append([]string{"test"}, say...)...); !strings.HasPrefix(got, "test-0 ") {
		t.Errorf("the train's test slot: %q", got)
	}
	if got, want := sh(t, dir, env, slot, append([]string{"lint"}, say...)...), "lint-1 "+filepath.Join(slots, "lint/tmp-1")+"\n"; got != want {
		t.Errorf("a lint slot: %q, want %q", got, want)
	}
	if out, err := run(t, dir, []string{"CHECK_TEST_SLOTS=0"}, slot, "test", "true"); exitCode(err) != 2 {
		t.Errorf("a pool of 0 slots should be refused (%v): %s", err, out)
	}

	// Hold the one agent slot, then ask for it again.
	state := filepath.Join(dir, "holder.state")
	holder := exec.CommandContext(t.Context(), slot, "test", "sleep", "2")
	holder.Env = toolEnv(t, append(env, "CHECK_SLOT_STATE="+state))
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if b, _ := os.ReadFile(state); strings.HasPrefix(string(b), "in test slot 1") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the holder never got its slot")
		}
	}
	if got := sh(t, dir, append(env, "CHECK_TRAIN=1"), slot, "test", "sh", "-c", "echo $CHECK_SLOT"); got != "test-0\n" {
		t.Errorf("the train should not wait behind an agent: %q", got)
	}
	out := sh(t, dir, env, slot, "test", "echo", "second ran")
	if err := holder.Wait(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"every test slot is busy; waiting", "got test slot 1 after", "second ran"} {
		if !strings.Contains(out, want) {
			t.Errorf("the second run's output lacks %q:\n%s", want, out)
		}
	}
}

// TestWaitCheck: it runs the check in the background, beats while it
// waits, ends with the check's last line and status, and a second call
// picks up a run the first one left at its time limit.
func TestWaitCheck(t *testing.T) {
	repo := fakeRepo(t, []string{"bin/task", "scripts/wait-check"}, map[string]string{
		".gitignore": "tmp/\n",
		"Taskfile.yml": `version: '3'
silent: true
tasks:
  check-slice: |-
    sleep ${SLEEP:-2}; echo "== bin/task check-slice: summary"; echo "  ok    one   2s"; echo "bin/task check-slice: all steps passed (2s; tests of 1 of 3 packages)"
  check: |-
    sleep 1; echo "bin/task check: FAILED: lint (1s; logs in tmp/check/)"; exit 1
`,
	})
	fast := []string{"WAIT_CHECK_HEARTBEAT=1"}

	out, err := run(t, repo, fast, "scripts/wait-check")
	if err != nil {
		t.Fatalf("wait-check: %v\n%s", err, out)
	}
	for _, want := range []string{"wait-check: started bin/task check-slice", "so far", "== bin/task check-slice: summary"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if line := lastLine(out); line != "bin/task check-slice: all steps passed (2s; tests of 1 of 3 packages)" {
		t.Errorf("last line is %q", line)
	}

	out, err = run(t, repo, fast, "scripts/wait-check", "check")
	if exitCode(err) != 1 || lastLine(out) != "bin/task check: FAILED: lint (1s; logs in tmp/check/)" {
		t.Errorf("a failed check should exit with its own status 1 and end with its line (%v):\n%s", err, out)
	}

	slow := append(fast, "SLEEP=3", "WAIT_CHECK_LIMIT=1")
	out, err = run(t, repo, slow, "scripts/wait-check")
	if exitCode(err) != 3 || !strings.Contains(out, "still running") {
		t.Errorf("at its limit it should exit 3 and say the check is still running (%v):\n%s", err, out)
	}
	out, err = run(t, repo, fast, "scripts/wait-check")
	if err != nil || !strings.Contains(out, "picking up the running bin/task check-slice") || !strings.HasPrefix(lastLine(out), "bin/task check-slice: all steps passed") {
		t.Errorf("a second call should pick the same run up (%v):\n%s", err, out)
	}

	out, err = run(t, repo, slow, "scripts/wait-check")
	if exitCode(err) != 3 {
		t.Fatalf("at its limit it should exit 3 (%v):\n%s", err, out)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(repo, "tmp/wait-check/status")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the background check never ended")
		}
	}
	out, err = run(t, repo, fast, "scripts/wait-check")
	if err != nil || !strings.Contains(out, "ended since you last looked") || strings.Contains(out, "started bin/task") {
		t.Errorf("a run that ended unseen should be reported, not run again (%v):\n%s", err, out)
	}
}

// TestWorktree: each worktree gets its own branch, port, test database
// prefix, temp folder and area, keeps the main checkout's other settings,
// and gets the commit hook.
func TestWorktree(t *testing.T) {
	repo := fakeRepo(t, []string{"bin/worktree", "scripts/install-hooks"}, map[string]string{
		".gitignore":             "tmp/\n.env.development\n",
		"internal/testkit/db.go": "package testkit\n\nconst (\n\tDefaultPrefix = \"app_test_\"\n)\n",
		"ownership.txt":          "internal/web/*  web\n",
	})
	write(t, repo, ".env.development", "MY_SETTING=kept\nPORT=8080\n", 0o644)

	sh(t, repo, nil, "bin/worktree", "fix-login", "web")
	// bin/worktree writes the real path. On a Mac the temp folder is under
	// /var, which is a link to /private/var.
	wt, err := filepath.EvalSymlinks(filepath.Join(filepath.Dir(repo), "repo.wt", "fix-login"))
	if err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(filepath.Join(wt, ".env.development"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"MY_SETTING=kept\n", "PORT=8101\n", "TEST_DB_PREFIX=app_test_fix_login_\n",
		"/app_dev_fix_login?", "TMPDIR=" + filepath.Join(wt, "tmp/tmpdir") + "\n", "AREA=web\n"} {
		if !strings.Contains(string(env), want) {
			t.Errorf("the worktree's .env.development lacks %q:\n%s", want, env)
		}
	}
	if strings.Contains(string(env), "PORT=8080") {
		t.Errorf("the worktree kept the main checkout's port:\n%s", env)
	}
	if got := strings.TrimSpace(sh(t, wt, nil, "git", "branch", "--show-current")); got != "fix-login" {
		t.Errorf("the worktree is on branch %q", got)
	}
	if got := strings.TrimSpace(sh(t, wt, nil, "git", "config", "core.hooksPath")); got != ".githooks" {
		t.Errorf("core.hooksPath is %q", got)
	}

	sh(t, repo, nil, "bin/worktree", "second")
	env, err = os.ReadFile(filepath.Join(filepath.Dir(repo), "repo.wt", "second", ".env.development"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env), "PORT=8102\n") || strings.Contains(string(env), "AREA=") {
		t.Errorf("the second worktree should get the next port and no area:\n%s", env)
	}

	for _, args := range [][]string{{"fix-login"}, {"Bad_Name"}, {"third", "no-such-area"}, {"a-name-long-enough-to-overflow-the-prefix"}} {
		if out, err := run(t, repo, nil, "bin/worktree", args...); exitCode(err) != 2 {
			t.Errorf("bin/worktree %q should be refused (%v): %s", args, err, out)
		}
	}
}

// TestCheckOwnership: a changed path outside the area fails, test files
// are free except the gate's, unmatched paths are free, and with no
// ownership.txt or no area it passes.
func TestCheckOwnership(t *testing.T) {
	repo := fakeRepo(t, []string{"bin/check-ownership", "scripts/changed-files"}, map[string]string{
		".gitignore":    "tmp/\n",
		"ownership.txt": "# glob area\ninternal/opstest/*  gate\ninternal/web/*  web\ninternal/db/*  data\n",
	})
	sh(t, repo, nil, "git", "switch", "-q", "-c", "work")
	for _, path := range []string{"internal/web/a.go", "internal/db/b.go", "internal/db/b_test.go", "internal/opstest/c_test.go", "README.md"} {
		write(t, repo, path, "x\n", 0o644)
	}

	out, err := run(t, repo, nil, "bin/check-ownership", "web")
	if exitCode(err) != 1 || !strings.Contains(out, "internal/db/b.go (area data)") || !strings.Contains(out, "internal/opstest/c_test.go (area gate)") ||
		strings.Contains(out, "b_test.go") || strings.Contains(out, "README") || strings.Contains(out, "web/a.go") {
		t.Errorf("bin/check-ownership web (%v):\n%s", err, out)
	}
	if got := sh(t, repo, nil, "bin/check-ownership", "--owner", "internal/web/deep/x.go"); got != "web\n" {
		t.Errorf("--owner: %q", got)
	}
	if out, err := run(t, repo, nil, "bin/check-ownership"); err != nil || !strings.Contains(out, "no area") {
		t.Errorf("with no area it should pass (%v): %s", err, out)
	}
	if out, err := run(t, repo, nil, "bin/check-ownership", "nobody"); exitCode(err) != 2 {
		t.Errorf("an unknown area should be refused (%v): %s", err, out)
	}
	if err := os.Remove(filepath.Join(repo, "ownership.txt")); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, repo, nil, "bin/check-ownership", "web"); err != nil || !strings.Contains(out, "no ownership.txt") {
		t.Errorf("with no ownership.txt it should pass (%v): %s", err, out)
	}
}

// trainRepo: main, and branches good1, bad (turns bin/task check red), good2,
// and clash (conflicts with good1).
func trainRepo(t *testing.T) string {
	t.Helper()
	repo := fakeRepo(t, []string{"bin/task", "bin/train"}, map[string]string{
		".gitignore": "tmp/\n.env.development\n",
		"README.md":  "zero\n",
		"Taskfile.yml": `version: '3'
silent: true
tasks:
  check: |-
    if [ -e BAD ]; then echo "bin/task check: FAILED: test (0s; logs in tmp/check/)"; exit 1; fi
    echo "bin/task check: all steps passed (0s)"
`,
	})
	for _, b := range []struct{ name, path, content string }{
		{"good1", "README.md", "one\n"}, {"bad", "BAD", "x\n"}, {"good2", "b.txt", "b\n"}, {"clash", "README.md", "two\n"},
	} {
		sh(t, repo, nil, "git", "switch", "-q", "-c", b.name, "main")
		write(t, repo, b.path, b.content, 0o644)
		commitAll(t, repo, "feat: "+b.name)
	}
	sh(t, repo, nil, "git", "switch", "-q", "main")
	return repo
}

func trainBranch(t *testing.T, repo string) string {
	t.Helper()
	branches := strings.Fields(sh(t, repo, nil, "git", "for-each-ref", "--format=%(refname:short)", "refs/heads/train/"))
	if len(branches) != 1 {
		t.Fatalf("want one train branch, have %q", branches)
	}
	return branches[0]
}

// TestTrainBouncesTheBadBranch: the train merges one by one, bounces a
// conflict, bisects a red check to the branch that caused it, lands the
// rest on a local train branch, leaves main alone and pushes nothing
// without --open-pr.
func TestTrainBouncesTheBadBranch(t *testing.T) {
	repo := trainRepo(t)
	mainBefore := sh(t, repo, nil, "git", "rev-parse", "main")

	out, err := run(t, repo, nil, "bin/train", "good1", "bad", "good2", "clash")
	if exitCode(err) != 1 {
		t.Fatalf("a train with bounced branches should exit 1 (%v):\n%s", err, out)
	}
	for _, want := range []string{
		"bounced clash: it conflicts with main or a branch before it",
		"bounced bad: bin/task check fails once it is merged after good1",
		"landed on train/",
		"gh pr create --base main --head train/",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("train output lacks %q:\n%s", want, out)
		}
	}
	train := trainBranch(t, repo)
	files := sh(t, repo, nil, "git", "ls-tree", "--name-only", train)
	if !strings.Contains(files, "b.txt") || strings.Contains(files, "BAD") {
		t.Errorf("the train branch should hold good1 and good2 only; its files: %q", files)
	}
	if got := sh(t, repo, nil, "git", "show", train+":README.md"); got != "one\n" {
		t.Errorf("README.md on the train branch is %q", got)
	}
	if got := sh(t, repo, nil, "git", "rev-parse", "main"); got != mainBefore {
		t.Error("the train moved main")
	}
	if matches, _ := filepath.Glob(filepath.Join(filepath.Dir(repo), "repo.wt", "train-*")); len(matches) != 0 {
		t.Errorf("the train left its worktree: %q", matches)
	}
	if _, err := os.Stat(filepath.Join(repo, ".git/train.lock")); err == nil {
		t.Error("the train left its lock")
	}

	write(t, filepath.Join(repo, ".git/train.lock"), "pid", strconv.Itoa(os.Getpid())+"\n", 0o644)
	if out, err := run(t, repo, nil, "bin/train", "good2"); exitCode(err) != 2 || !strings.Contains(out, "another train is running") {
		t.Errorf("a second train should stop at the lock (%v):\n%s", err, out)
	}
}

// TestTrainNeverPushesMain: with --open-pr the train pushes only its own
// train/<time> branch and opens one pull request; it never pushes main and
// never merges.
func TestTrainNeverPushesMain(t *testing.T) {
	repo := trainRepo(t)
	remote := filepath.Join(filepath.Dir(repo), "remote.git")
	sh(t, repo, nil, "git", "init", "-q", "--bare", remote)
	sh(t, repo, nil, "git", "remote", "add", "origin", remote)
	sh(t, repo, nil, "git", "push", "-q", "origin", "main")
	remoteMain := sh(t, repo, nil, "git", "rev-parse", "origin/main")

	fakeBin := filepath.Join(filepath.Dir(repo), "fakebin")
	ghLog := filepath.Join(filepath.Dir(repo), "gh.log")
	write(t, fakeBin, "gh", "#!/bin/sh\necho \"$@\" >> '"+ghLog+"'\n", 0o755)
	path := []string{"PATH=" + fakeBin + string(os.PathListSeparator) + os.Getenv("PATH")}

	out, err := run(t, repo, path, "bin/train", "--open-pr", "good1", "good2")
	if err != nil {
		t.Fatalf("bin/train --open-pr: %v\n%s", err, out)
	}
	train := trainBranch(t, repo)
	refs := sh(t, repo, nil, "git", "ls-remote", "--heads", remote)
	if !strings.Contains(refs, strings.TrimSpace(remoteMain)+"\trefs/heads/main\n") {
		t.Errorf("the remote's main moved:\n%s", refs)
	}
	if !strings.Contains(refs, "\trefs/heads/"+train+"\n") || strings.Count(refs, "\n") != 2 {
		t.Errorf("the remote should hold the branches main and %s only:\n%s", train, refs)
	}
	gh, err := os.ReadFile(ghLog)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(gh, []byte("pr create --base main --head "+train+" --title chore: merge train of 2 branches --body-file ")) || bytes.Count(gh, []byte("\n")) != 1 {
		t.Errorf("gh should be called once, to create the pull request: %q", gh)
	}

	// The same, in the script's text: one push, of the train branch only,
	// and no merge of a pull request.
	source := read(t, "bin/train")
	pushes := regexp.MustCompile(`(?m)^\s*git push.*$`).FindAllString(source, -1)
	if len(pushes) != 1 || !strings.Contains(pushes[0], `"refs/heads/$train:refs/heads/$train"`) {
		t.Errorf("bin/train must push only refs/heads/$train:refs/heads/$train; its push lines: %q", pushes)
	}
	if strings.Contains(source, "pr merge") {
		t.Error("bin/train must never merge a pull request")
	}
}

// TestNotesOneFilePerHandoff: notes are one new file per handoff,
// docs/notes/<area>/<yyyy-mm-dd>-<topic>.md, so two branches never edit one
// notes file and notes never conflict (no union merge setting is needed).
func TestNotesOneFilePerHandoff(t *testing.T) {
	name := regexp.MustCompile(`^[a-z0-9-]+/\d{4}-\d{2}-\d{2}-[a-z0-9-]+\.md$`)
	notes := filepath.Join(root, "docs/notes")
	err := filepath.WalkDir(notes, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(notes, path)
		if err != nil {
			return err
		}
		if rel != "README.md" && !name.MatchString(filepath.ToSlash(rel)) {
			t.Errorf("docs/notes/%s: a handoff note is docs/notes/<area>/<yyyy-mm-dd>-<topic>.md", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestAgentRulesAreWritten: the brief templates and AGENTS.md carry the
// rules the tooling depends on.
func TestAgentRulesAreWritten(t *testing.T) {
	for _, path := range []string{"docs/agents/README.md", "docs/agents/brief-common.md", "docs/agents/brief-task.md", "docs/agents/brief-risk.md"} {
		read(t, path)
	}
	common := read(t, "docs/agents/brief-common.md")
	for _, want := range []string{"scripts/wait-check", "last line", "pkill", "ready <branch> <sha>"} {
		if !strings.Contains(common, want) {
			t.Errorf("docs/agents/brief-common.md must say %q", want)
		}
	}
	agents := read(t, "AGENTS.md")
	for _, want := range []string{"bin/task check-slice", "scripts/wait-check", "docs/agents/"} {
		if !strings.Contains(agents, want) {
			t.Errorf("AGENTS.md must say %q", want)
		}
	}
}
