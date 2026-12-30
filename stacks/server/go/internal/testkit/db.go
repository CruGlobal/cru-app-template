// Package testkit is what tests share: a fresh migrated database per test
// (DB), the two-at-once helper (Race), and a quiet logger.
//
// Point TEST_DATABASE_URL at a Postgres server where the user may CREATE
// DATABASE (the database in the URL is only used to issue CREATE and DROP).
// `bin/task check` sets it to the docker compose server. When it is unset the
// test skips, unless CI is set, in which case it fails: CI must never skip
// the database tests without saying so.
//
// The first caller on a server builds a template database by running the
// real migrations, named after a hash of the migration SQL so a schema
// change gets a new template. Each test then clones it with CREATE DATABASE
// ... TEMPLATE, which takes milliseconds, and drops its clone at the end.
// Building and cloning take turns under an advisory lock, because `go test`
// runs packages as separate processes.
package testkit

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"__CRU_GO_MODULE__/internal/db"
)

const (
	// EnvURL names the variable holding the test server's URL.
	EnvURL = "TEST_DATABASE_URL"
	// EnvPrefix names the variable that overrides DefaultPrefix. Give each
	// worktree its own prefix (TEST_DB_PREFIX in its .env.development) so
	// one worktree can drop its leftovers without touching another's.
	EnvPrefix = "TEST_DB_PREFIX"
	// DefaultPrefix starts the name of every database the tests create.
	// It must be unique to this repo on a shared server: change it when you
	// start a new app from the template.
	DefaultPrefix = "app_test_"
)

var prefixPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{2,34}_$`)

// DB is one test's database.
type DB struct {
	Name string
	URL  string
	Pool *pgxpool.Pool
}

// Logger returns a logger that throws everything away.
func Logger() *slog.Logger { return slog.New(slog.DiscardHandler) }

// Prefix returns the database name prefix in use: TEST_DB_PREFIX when set,
// DefaultPrefix otherwise. It is lower case letters, digits and underscores,
// and ends in an underscore.
func Prefix(tb testing.TB) string {
	tb.Helper()
	p := os.Getenv(EnvPrefix)
	if p == "" {
		p = DefaultPrefix
	}
	if !prefixPattern.MatchString(p) {
		tb.Fatalf("testkit: %s=%q must match %s", EnvPrefix, p, prefixPattern)
	}
	return p
}

// ServerURL returns TEST_DATABASE_URL. Without it the test skips, or fails
// when CI is set.
func ServerURL(tb testing.TB) string {
	tb.Helper()
	u := os.Getenv(EnvURL)
	if u == "" {
		if os.Getenv("CI") != "" {
			tb.Fatalf("testkit: %s must be set when CI is set", EnvURL)
		}
		tb.Skipf("testkit: %s is not set; skipping a database test (bin/task check sets it)", EnvURL)
	}
	return u
}

// NewDB returns a pool on a new database cloned from the migrated template.
// The database is dropped when the test ends.
func NewDB(tb testing.TB) *DB {
	tb.Helper()
	return create(tb, true)
}

// NewEmptyDB returns a pool on a new database with nothing in it, for
// testing the migration runner itself.
func NewEmptyDB(tb testing.TB) *DB {
	tb.Helper()
	return create(tb, false)
}

func create(tb testing.TB, migrated bool) *DB {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	server := ServerURL(tb)
	prefix := Prefix(tb)

	admin, err := pgx.Connect(ctx, server)
	if err != nil {
		tb.Fatalf("testkit: connect to %s: %v", EnvURL, err)
	}
	defer func() { _ = admin.Close(context.Background()) }()
	lock := lockKey(prefix)
	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock($1)", lock); err != nil {
		tb.Fatalf("testkit: lock: %v", err)
	}
	defer func() { _, _ = admin.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", lock) }()

	name := prefix + randomHex(tb)
	create := "CREATE DATABASE " + pgx.Identifier{name}.Sanitize()
	if migrated {
		tmpl, err := ensureTemplate(ctx, admin, server, prefix)
		if err != nil {
			tb.Fatalf("testkit: template: %v", err)
		}
		create += " TEMPLATE " + pgx.Identifier{tmpl}.Sanitize()
	}
	if _, err := admin.Exec(ctx, create); err != nil {
		tb.Fatalf("testkit: create %s: %v", name, err)
	}

	dbURL, err := withDatabase(server, name)
	if err != nil {
		tb.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		tb.Fatalf("testkit: open %s: %v", name, err)
	}
	tb.Cleanup(func() {
		pool.Close()
		drop(tb, server, name)
	})
	return &DB{Name: name, URL: dbURL, Pool: pool}
}

func drop(tb testing.TB, server, name string) {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, server)
	if err != nil {
		tb.Logf("testkit: cleanup connect: %v", err)
		return
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
		tb.Logf("testkit: drop %s: %v", name, err)
	}
}

// ensureTemplate builds the migrated template if it is not there yet. The
// caller holds the advisory lock. It migrates under a scratch name and
// renames only on success, so a crash never leaves a half-built template.
func ensureTemplate(ctx context.Context, admin *pgx.Conn, server, prefix string) (string, error) {
	hash, err := migrationsHash()
	if err != nil {
		return "", err
	}
	tmpl := prefix + "tmpl_" + hash
	var exists bool
	if err := admin.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", tmpl).Scan(&exists); err != nil {
		return "", err
	}
	if exists {
		return tmpl, nil
	}
	building := tmpl + "_building"
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{building}.Sanitize()+" WITH (FORCE)"); err != nil {
		return "", err
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{building}.Sanitize()); err != nil {
		return "", err
	}
	u, err := withDatabase(server, building)
	if err != nil {
		return "", err
	}
	pool, err := pgxpool.New(ctx, u)
	if err != nil {
		return "", err
	}
	_, err = db.Migrate(ctx, pool, Logger())
	pool.Close()
	if err != nil {
		return "", fmt.Errorf("migrate template: %w", err)
	}
	if _, err := admin.Exec(ctx, "ALTER DATABASE "+pgx.Identifier{building}.Sanitize()+" RENAME TO "+pgx.Identifier{tmpl}.Sanitize()); err != nil {
		return "", err
	}
	return tmpl, nil
}

// migrationsHash fingerprints every migration's name and SQL.
func migrationsHash() (string, error) {
	all, err := db.Migrations()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, m := range all {
		_, _ = h.Write([]byte(m.Version + "\x00" + m.SQL + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// lockKey turns the prefix into the advisory lock key, so two repos on one
// server do not wait on each other.
func lockKey(prefix string) int64 {
	sum := sha256.Sum256([]byte("testkit " + prefix))
	return int64(binary.BigEndian.Uint64(sum[:8]) >> 1)
}

func withDatabase(server, name string) (string, error) {
	u, err := url.Parse(server)
	if err != nil {
		return "", fmt.Errorf("testkit: %s must be a postgres:// URL: %w", EnvURL, err)
	}
	u.Path = "/" + name
	return u.String(), nil
}

func randomHex(tb testing.TB) string {
	tb.Helper()
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		tb.Fatal(err)
	}
	return hex.EncodeToString(b)
}
