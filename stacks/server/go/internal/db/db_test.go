package db

import (
	"strings"
	"testing"
)

func TestMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		s    Settings
		want Mode
	}{
		{"nothing set", Settings{}, ModeOff},
		{"url", Settings{URL: "postgres://localhost/app"}, ModePassword},
		{"password", Settings{Password: "secret"}, ModePassword},
		{"iam", Settings{Host: "10.0.0.5", Name: "app", User: "app-sa"}, ModeIAM},
		{"iam missing a var", Settings{Host: "10.0.0.5", Name: "app"}, ModeOff},
		{"password wins over iam", Settings{Password: "secret", Host: "10.0.0.5", Name: "app", User: "app-sa"}, ModePassword},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.s.Mode(); got != tt.want {
				t.Errorf("Mode() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestConfigPasswordParts(t *testing.T) {
	t.Parallel()

	cfg, err := poolConfig(Settings{Host: "db.example.internal", Name: "app", User: "app", Password: "p@ss:w/rd"})
	if err != nil {
		t.Fatal(err)
	}
	conn := cfg.ConnConfig
	if conn.Host != "db.example.internal" || conn.Database != "app" || conn.User != "app" {
		t.Errorf("got host %q, database %q, user %q", conn.Host, conn.Database, conn.User)
	}
	if conn.Password != "p@ss:w/rd" {
		t.Errorf("password did not survive escaping: got %q", conn.Password)
	}
}

func TestConfigIAM(t *testing.T) {
	t.Parallel()

	cfg, err := poolConfig(Settings{Host: "10.0.0.5", Name: "app", User: "app-sa@example-project.iam"})
	if err != nil {
		t.Fatal(err)
	}
	conn := cfg.ConnConfig
	if conn.Host != "10.0.0.5" || conn.Port != 5432 || conn.Database != "app" {
		t.Errorf("got host %q, port %d, database %q", conn.Host, conn.Port, conn.Database)
	}
	if conn.User != "app-sa@example-project.iam" {
		t.Errorf("got user %q", conn.User)
	}
	// IAM mode always encrypts, and never checks the per-instance certificate.
	if conn.TLSConfig == nil || !conn.TLSConfig.InsecureSkipVerify {
		t.Errorf("want TLS without certificate checks, got %+v", conn.TLSConfig)
	}
	if len(conn.Fallbacks) != 0 {
		t.Errorf("want no plaintext fallback, got %d", len(conn.Fallbacks))
	}
}

func TestConfigOff(t *testing.T) {
	t.Parallel()

	s := Settings{Host: "10.0.0.5"}
	if _, err := poolConfig(s); err == nil {
		t.Fatal("want an error when nothing is configured")
	}
	err := s.Check()
	if err == nil {
		t.Fatal("Check: want an error when nothing is configured")
	}
	if !strings.Contains(err.Error(), "DATABASE_NAME, DATABASE_USER") {
		t.Errorf("error should name the missing variables: %v", err)
	}
	if (Settings{URL: "postgres://localhost/app"}).Check() != nil {
		t.Error("Check: a DATABASE_URL is enough")
	}
}

func TestConfigPasswordWithoutHost(t *testing.T) {
	t.Parallel()

	// No DATABASE_HOST: pgx falls back to its own default rather than failing.
	cfg, err := poolConfig(Settings{Name: "app", User: "app", Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConnConfig.Host == "" {
		t.Error("want pgx's default host, got none")
	}
}
