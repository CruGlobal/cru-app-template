package testkit

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRace(t *testing.T) {
	var running atomic.Int32
	boom := errors.New("boom")
	errs := Race(
		func() error { running.Add(1); return nil },
		func() error { running.Add(1); return boom },
		func() error { running.Add(1); return nil },
	)
	if running.Load() != 3 {
		t.Fatalf("%d functions ran, want 3", running.Load())
	}
	if len(errs) != 3 || errs[0] != nil || !errors.Is(errs[1], boom) || errs[2] != nil {
		t.Fatalf("errors are not in argument order: %v", errs)
	}
	if Winners(errs) != 2 {
		t.Fatalf("winners: %d, want 2", Winners(errs))
	}
}

func TestNewDBIsMigratedAndPrivate(t *testing.T) {
	ctx := t.Context()
	one, two := NewDB(t), NewDB(t)
	if one.Name == two.Name || !strings.HasPrefix(one.Name, Prefix(t)) {
		t.Fatalf("database names: %q and %q, prefix %q", one.Name, two.Name, Prefix(t))
	}
	if _, err := one.Pool.Exec(ctx, "INSERT INTO tasks (title) VALUES ('only in one')"); err != nil {
		t.Fatalf("the clone is not migrated: %v", err)
	}
	var n int
	if err := two.Pool.QueryRow(ctx, "SELECT count(*) FROM tasks").Scan(&n); err != nil || n != 0 {
		t.Fatalf("the second database sees %d rows (%v), want 0", n, err)
	}
}

func TestPrefixFromEnv(t *testing.T) {
	t.Setenv(EnvPrefix, "myapp_wt1_")
	if got := Prefix(t); got != "myapp_wt1_" {
		t.Fatalf("prefix: %q", got)
	}
	for _, bad := range []string{"NoCaps_", "no-dash_", "nounderscore", "x_", `a"; drop_`} {
		if prefixPattern.MatchString(bad) {
			t.Errorf("the prefix %q must be refused", bad)
		}
	}
}
