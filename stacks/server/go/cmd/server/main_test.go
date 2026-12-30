package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunUsage(t *testing.T) {
	for _, args := range [][]string{{"nope"}, {"serve", "extra"}, {"worker", "extra"}} {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), args, func(string) string { return "" }, &stdout, &stderr)
		if code != 2 || !strings.Contains(stderr.String(), "usage: server [serve | worker | migrate]") {
			t.Errorf("run(%v): exit %d, stderr %q", args, code, stderr.String())
		}
	}
}

// Every role reads its settings first, and stops when they are missing.
func TestRunFailsWithoutSettings(t *testing.T) {
	for _, role := range []string{"worker", "migrate"} {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), []string{role}, func(string) string { return "" }, &stdout, &stderr)
		if code != 1 || !strings.Contains(stderr.String(), "server "+role+": database is not configured") {
			t.Errorf("server %s with no settings: exit %d, stderr %q", role, code, stderr.String())
		}
	}
}

// With no argument the binary serves: the image's CMD is just ["/server"].
func TestRunServesByDefault(t *testing.T) {
	for _, args := range [][]string{nil, {"serve"}} {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), args, func(string) string { return "" }, &stdout, &stderr)
		if code != 1 || !strings.Contains(stderr.String(), "server serve: database is not configured") {
			t.Errorf("run(%v) with no settings: exit %d, stderr %q", args, code, stderr.String())
		}
	}
}

func TestLoadDevEnvDropsQuotes(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env.development")
	content := "# comment\nDEV_A=\"a@cru.org\"\nDEV_B='b@cru.org'\nDEV_C = c@cru.org\nDEV_D=\"d\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"DEV_A", "DEV_B", "DEV_C", "DEV_D"} {
		t.Setenv(key, "")
		_ = os.Unsetenv(key)
	}

	loadDevEnv(path)

	want := map[string]string{"DEV_A": "a@cru.org", "DEV_B": "b@cru.org", "DEV_C": "c@cru.org", "DEV_D": `"d`}
	for key, value := range want {
		if got := os.Getenv(key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
}

// A variable that is already set wins over the file.
func TestLoadDevEnvKeepsWhatIsSet(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env.development")
	if err := os.WriteFile(path, []byte("DEV_SET=from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEV_SET", "from-env")

	loadDevEnv(path)

	if got := os.Getenv("DEV_SET"); got != "from-env" {
		t.Errorf("DEV_SET = %q, want the value already set", got)
	}
}
