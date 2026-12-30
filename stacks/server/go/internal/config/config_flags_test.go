package config

import (
	"strings"
	"testing"
)

func TestLoadFlags(t *testing.T) {
	f, err := LoadFlags(env(map[string]string{}))
	if err != nil {
		t.Fatal(err)
	}
	if f != (Flags{}) {
		t.Fatalf("no settings must mean no URL and the role's default mode, got %+v", f)
	}
	f, err = LoadFlags(env(map[string]string{"CRU_FLAGS_URL": " https://flags.example.org/app.json ", "CRU_FLAGS_REFRESH_MODE": "on-demand"}))
	if err != nil {
		t.Fatal(err)
	}
	if f.URL != "https://flags.example.org/app.json" || f.RefreshMode != "on-demand" {
		t.Fatalf("settings: %+v", f)
	}
	if _, err := LoadFlags(env(map[string]string{"CRU_FLAGS_REFRESH_MODE": "sometimes"})); err == nil || !strings.Contains(err.Error(), "CRU_FLAGS_REFRESH_MODE") {
		t.Fatalf("an unknown refresh mode must be refused, got %v", err)
	}
}
