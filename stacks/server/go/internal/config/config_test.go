package config

import (
	"strings"
	"testing"

	"__CRU_GO_MODULE__/internal/db"
	"__CRU_GO_MODULE__/internal/errreport"
)

func env(pairs map[string]string) func(string) string {
	return func(k string) string { return pairs[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"DATABASE_URL": "postgres://x/y"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Env != Development || c.Port != "8080" {
		t.Fatalf("defaults: env %q port %q", c.Env, c.Port)
	}
	if len(c.SessionSecret) < minSecretLen {
		t.Fatalf("development must get a random secret, got %d characters", len(c.SessionSecret))
	}
}

const longSecret = "0123456789abcdef0123456789abcdef"

// TestLoadDatabase: every DATABASE_* variable lands in Database, so
// internal/db never reads the environment itself.
func TestLoadDatabase(t *testing.T) {
	c, err := Load(env(map[string]string{
		"APP_ENV":           "production",
		"SESSION_SECRET":    longSecret,
		"DATABASE_HOST":     "10.0.0.5",
		"DATABASE_NAME":     "app",
		"DATABASE_USER":     "app-sa@example-project.iam",
		"DATABASE_PASSWORD": "",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := db.Settings{Host: "10.0.0.5", Name: "app", User: "app-sa@example-project.iam"}
	if c.Database != want || c.Database.Mode() != db.ModeIAM {
		t.Fatalf("database settings: %+v (mode %s), want %+v", c.Database, c.Database.Mode(), want)
	}
	c, err = Load(env(map[string]string{"DATABASE_URL": "postgres://x/y", "DATABASE_PASSWORD": "pw"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Database.URL != "postgres://x/y" || c.Database.Password != "pw" {
		t.Fatalf("database settings: %+v", c.Database)
	}
}

// TestLoadErrReport: the four error report variables land in ErrReport, and
// with none of them set error reports are off.
func TestLoadErrReport(t *testing.T) {
	c, err := Load(env(map[string]string{
		"DATABASE_URL":         "postgres://x/y",
		"ROLLBAR_ACCESS_TOKEN": "test-token",
		"ROLLBAR_ENDPOINT":     "http://127.0.0.1:9/api/1/item/",
		"ENVIRONMENT":          "staging",
		"GIT_SHA":              "abc123",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := errreport.Settings{Token: "test-token", Endpoint: "http://127.0.0.1:9/api/1/item/", Environment: "staging", CodeVersion: "abc123"}
	if c.ErrReport != want {
		t.Fatalf("error report settings: %+v, want %+v", c.ErrReport, want)
	}
	c, err = Load(env(map[string]string{"DATABASE_URL": "postgres://x/y"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.ErrReport.Enabled() {
		t.Fatalf("error reports are on with no settings: %+v", c.ErrReport)
	}
}

func TestLoadRefuses(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"no database", map[string]string{}, "database is not configured"},
		{"half the IAM settings", map[string]string{"DATABASE_HOST": "10.0.0.5"}, "DATABASE_NAME, DATABASE_USER"},
		{"unknown env", map[string]string{"DATABASE_URL": "x", "APP_ENV": "staging"}, "APP_ENV"},
		{"production without secret", map[string]string{"DATABASE_URL": "x", "APP_ENV": "production"}, "SESSION_SECRET"},
		{"production with short secret", map[string]string{"DATABASE_URL": "x", "APP_ENV": "production", "SESSION_SECRET": "short"}, "SESSION_SECRET"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(env(tc.env))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error naming %s, got %v", tc.want, err)
			}
		})
	}
}
