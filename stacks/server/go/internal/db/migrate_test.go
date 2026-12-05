package db_test

import (
	"slices"
	"testing"

	"__CRU_GO_MODULE__/internal/db"
	"__CRU_GO_MODULE__/internal/testkit"
)

func TestMigrate(t *testing.T) {
	d := testkit.NewEmptyDB(t)
	ctx := t.Context()
	all, err := db.Migrations()
	if err != nil || len(all) == 0 {
		t.Fatalf("migrations: %d %v", len(all), err)
	}
	want := make([]string, 0, len(all))
	for _, m := range all {
		want = append(want, m.Version)
	}
	if !slices.IsSorted(want) {
		t.Fatalf("migrations are not in name order: %v", want)
	}

	applied, err := db.Migrate(ctx, d.Pool, testkit.Logger())
	if err != nil || !slices.Equal(applied, want) {
		t.Fatalf("first run applied %v (%v), want %v", applied, err, want)
	}
	again, err := db.Migrate(ctx, d.Pool, testkit.Logger())
	if err != nil || len(again) != 0 {
		t.Fatalf("second run applied %v (%v), want nothing", again, err)
	}
	var recorded int
	if err := d.Pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations").Scan(&recorded); err != nil || recorded != len(want) {
		t.Fatalf("schema_migrations has %d rows (%v), want %d", recorded, err, len(want))
	}
}

// Two migrate runs at once (two instances starting together) take turns:
// both succeed and each migration is applied once.
func TestMigrateTwoAtOnce(t *testing.T) {
	d := testkit.NewEmptyDB(t)
	ctx := t.Context()
	counts := make([]int, 2)
	run := func(i int) func() error {
		return func() error {
			applied, err := db.Migrate(ctx, d.Pool, testkit.Logger())
			counts[i] = len(applied)
			return err
		}
	}
	for _, err := range testkit.Race(run(0), run(1)) {
		if err != nil {
			t.Fatal(err)
		}
	}
	all, err := db.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	if counts[0]+counts[1] != len(all) {
		t.Fatalf("the two runs applied %d and %d migrations, want %d in total", counts[0], counts[1], len(all))
	}
}
