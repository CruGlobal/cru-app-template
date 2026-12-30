package config

import (
	"strings"
	"testing"
)

func TestLoadSignIn(t *testing.T) {
	s, err := LoadSignIn(env(map[string]string{"IAP_AUDIENCE": " /projects/0/locations/r/services/s "}), Production)
	if err != nil {
		t.Fatal(err)
	}
	if s.IAPAudience != "/projects/0/locations/r/services/s" || s.DevEmail != "" {
		t.Fatalf("production: audience %q, bypass %q", s.IAPAudience, s.DevEmail)
	}
	s, err = LoadSignIn(env(map[string]string{"CRU_IAP_DEV_BYPASS_EMAIL": " Dev@Example.com ", "CRU_IAP_DEV_BYPASS_NAME": "Dev"}), Development)
	if err != nil {
		t.Fatal(err)
	}
	if s.DevEmail != "dev@example.com" || s.DevName != "Dev" {
		t.Fatalf("development bypass: %q %q", s.DevEmail, s.DevName)
	}
}

func TestLoadSignInRefuses(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		in   Env
		want string
	}{
		{"bypass in production", map[string]string{"CRU_IAP_DEV_BYPASS_EMAIL": "dev@example.com"}, Production, "unless APP_ENV is development"},
		{"bypass in test", map[string]string{"CRU_IAP_DEV_BYPASS_EMAIL": "dev@example.com"}, Test, "unless APP_ENV is development"},
		{"bypass with an audience", map[string]string{"CRU_IAP_DEV_BYPASS_EMAIL": "dev@example.com", "IAP_AUDIENCE": "/projects/0/locations/r/services/s"}, Development, "CRU_IAP_DEV_BYPASS_EMAIL is refused"},
		{"bypass on Cloud Run", map[string]string{"CRU_IAP_DEV_BYPASS_EMAIL": "dev@example.com", "K_SERVICE": "app"}, Development, "CRU_IAP_DEV_BYPASS_EMAIL is refused"},
		{"bypass that is not an email", map[string]string{"CRU_IAP_DEV_BYPASS_EMAIL": "true"}, Development, "CRU_IAP_DEV_BYPASS_EMAIL is refused"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := LoadSignIn(env(tc.env), tc.in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error naming %s, got %v", tc.want, err)
			}
			if s != (SignIn{}) {
				t.Fatalf("a refusal still returned settings: %+v", s)
			}
		})
	}
}
