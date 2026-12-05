// Package config reads the app's settings from the environment. Nothing else
// in the app calls os.Getenv, so every setting is listed here.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"__CRU_GO_MODULE__/internal/db"
	"__CRU_GO_MODULE__/internal/errreport"
)

// Env is where the app runs.
type Env string

// The environments the app knows.
const (
	Development Env = "development"
	Test        Env = "test"
	Production  Env = "production"
)

// minSecretLen is the shortest SESSION_SECRET production accepts.
const minSecretLen = 32

// Config is every setting the app reads.
type Config struct {
	// Env is APP_ENV (default development). The image sets production.
	Env Env
	// Port is PORT (default 8080).
	Port string
	// Database is DATABASE_URL, or DATABASE_HOST, DATABASE_NAME,
	// DATABASE_USER and DATABASE_PASSWORD (see internal/db).
	Database db.Settings
	// SessionSecret is SESSION_SECRET, the key the session cookie is sealed
	// with. Production needs at least 32 characters. Outside production an
	// empty value gets a random one, so sessions end when the process does.
	SessionSecret string
	// ErrReport is ROLLBAR_ACCESS_TOKEN, ROLLBAR_ENDPOINT, ENVIRONMENT and
	// GIT_SHA, for error reports to Flightdeck (see internal/errreport). The
	// app's Terraform sets them; without the token and the endpoint nothing
	// is sent.
	ErrReport errreport.Settings
}

// Load builds a Config from getenv (os.Getenv in the binary, a map in tests).
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Env:  Env(getenv("APP_ENV")),
		Port: getenv("PORT"),
		Database: db.Settings{
			URL:      getenv("DATABASE_URL"),
			Host:     getenv("DATABASE_HOST"),
			Name:     getenv("DATABASE_NAME"),
			User:     getenv("DATABASE_USER"),
			Password: getenv("DATABASE_PASSWORD"),
		},
		SessionSecret: getenv("SESSION_SECRET"),
		ErrReport: errreport.Settings{
			Token:       getenv("ROLLBAR_ACCESS_TOKEN"),
			Endpoint:    getenv("ROLLBAR_ENDPOINT"),
			Environment: getenv("ENVIRONMENT"),
			CodeVersion: getenv("GIT_SHA"),
		},
	}
	if c.Env == "" {
		c.Env = Development
	}
	switch c.Env {
	case Development, Test, Production:
	default:
		return Config{}, fmt.Errorf("APP_ENV must be development, test or production, not %q", c.Env)
	}
	if c.Port == "" {
		c.Port = "8080"
	}
	if err := c.Database.Check(); err != nil {
		return Config{}, err
	}
	if c.SessionSecret == "" && c.Env != Production {
		secret, err := randomSecret()
		if err != nil {
			return Config{}, err
		}
		c.SessionSecret = secret
	}
	if len(c.SessionSecret) < minSecretLen {
		return Config{}, fmt.Errorf("SESSION_SECRET must be at least %d characters", minSecretLen)
	}
	return c, nil
}

// IsProduction reports whether cookies must be Secure and errors terse.
func (c Config) IsProduction() bool { return c.Env == Production }

func randomSecret() (string, error) {
	b := make([]byte, minSecretLen)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random session secret: %w", err)
	}
	return hex.EncodeToString(b), nil
}
