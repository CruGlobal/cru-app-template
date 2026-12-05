package config

import (
	"fmt"
	"strings"
)

// Flags is the feature-flag settings of a new app. bin/use-stack leaves this
// file out of a port, which uses no flags.
type Flags struct {
	// URL is CRU_FLAGS_URL, the flag document. The app's Terraform module
	// sets it in release-candidate and production. It is absent on a laptop,
	// in CI and in tests, and then every flag reads off.
	URL string
	// RefreshMode is CRU_FLAGS_REFRESH_MODE: "background", "on-demand", or
	// empty for the role's own default (cmd/server/flags.go).
	RefreshMode string
}

// LoadFlags reads the feature-flag settings from getenv.
func LoadFlags(getenv func(string) string) (Flags, error) {
	f := Flags{
		URL:         strings.TrimSpace(getenv("CRU_FLAGS_URL")),
		RefreshMode: strings.TrimSpace(getenv("CRU_FLAGS_REFRESH_MODE")),
	}
	switch f.RefreshMode {
	case "", "background", "on-demand":
	default:
		return Flags{}, fmt.Errorf("CRU_FLAGS_REFRESH_MODE must be background or on-demand, not %q", f.RefreshMode)
	}
	return f, nil
}
