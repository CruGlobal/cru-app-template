package main

import (
	"bytes"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/testkit"
	"__CRU_GO_MODULE__/internal/web"
)

// bootAudience is the IAP audience the boot tests deploy with. It has the
// shape of a real one and names nothing real.
const bootAudience = "/projects/000000000000/locations/test-region/services/boot-test"

// gateEnv is what the platform adds for sign-in: on Cloud Run, the IAP
// audience. Without it the server refuses to start.
func gateEnv() []string {
	return []string{"IAP_AUDIENCE=" + bootAudience}
}

// TestGateBehindIAP builds the real gate from the deploy's settings and
// puts it in front of the real web app, with no database: enough for
// requests the gate answers. /up answers a stranger; everything else, the
// catch-all and the static files included, needs IAP's signed assertion.
func TestGateBehindIAP(t *testing.T) {
	settings := map[string]string{"IAP_AUDIENCE": bootAudience, "K_SERVICE": "app"}
	cfg := config.Config{Env: config.Production, SessionSecret: "test-secret-test-secret-test-secret-0000"}
	gate, err := newGate(cfg, func(k string) string { return settings[k] }, testkit.Logger())
	if err != nil {
		t.Fatal(err)
	}
	app, err := web.New(web.Deps{Config: cfg, Log: testkit.Logger(), Tasks: tasks.New(nil, nil), Gate: gate})
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) int {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := get("/up"); code != http.StatusOK {
		t.Errorf("GET /up = %d, want 200", code)
	}
	for _, path := range []string{"/", "/nope", "/api/tasks", "/static/app.css"} {
		if code := get(path); code != http.StatusUnauthorized {
			t.Errorf("GET %s = %d, want 401", path, code)
		}
	}
}

// TestBootBehindIAP boots the real binary twice. In production a request
// with no IAP assertion gets 401, as a page or as JSON, with an
// iap_rejected log line. On a developer machine the dev bypass signs every
// request in as the named person, and the logs say the bypass is on.
func TestBootBehindIAP(t *testing.T) {
	bin := buildServer(t)

	t.Run("production", func(t *testing.T) {
		p := boot(t, bin, productionEnv(testkit.NewDB(t))...)
		status, body, err := httpGet(t.Context(), p.base+"/")
		if err != nil || status != http.StatusUnauthorized || !strings.Contains(body, "Sign-in required</h1>") {
			t.Fatalf("GET / with no sign-in: %d %v\n%s", status, err, body)
		}
		status, body, err = httpGet(t.Context(), p.base+"/api/tasks")
		if err != nil || status != http.StatusUnauthorized || body != `{"error":"Sign-in required"}` {
			t.Fatalf("GET /api/tasks with no sign-in: %d %v\n%s", status, err, body)
		}
		logs := p.stop(t)
		for _, want := range []string{`"msg":"iap_rejected"`, `"reason":"missing_token"`, `"method":"GET"`, `"path":"/api/tasks"`} {
			if !strings.Contains(logs, want) {
				t.Errorf("the logs lack %s:\n%s", want, logs)
			}
		}
	})

	t.Run("development", func(t *testing.T) {
		d := testkit.NewDB(t)
		p := boot(t, bin, "APP_ENV=development", "DATABASE_URL="+d.URL, "CRU_IAP_DEV_BYPASS_EMAIL=dev@example.com")
		status, body, err := httpGet(t.Context(), p.base+"/")
		if err != nil || status != http.StatusOK || !strings.Contains(body, "<h1>Tasks</h1>") || !strings.Contains(body, "dev@example.com") {
			t.Fatalf("GET / with the bypass: %d %v\n%s", status, err, body)
		}
		if logs := p.stop(t); !strings.Contains(logs, "sign-in bypass is ON") {
			t.Errorf("the logs do not warn that the bypass is on:\n%s", logs)
		}
	})
}

// TestRunRefusesToServeWithoutSignIn: the web server does not start when
// sign-in is not set up, or when the development bypass is asked for
// anywhere but on a developer machine. Each stops before the database is
// opened.
func TestRunRefusesToServeWithoutSignIn(t *testing.T) {
	production := map[string]string{
		"APP_ENV":        "production",
		"DATABASE_URL":   "postgres://127.0.0.1:1/nothing",
		"SESSION_SECRET": "boot-test-secret-boot-test-secret-0000",
	}
	cases := []struct {
		name  string
		extra map[string]string
		want  string
	}{
		{"no audience", nil, "IAP_AUDIENCE is not set"},
		{"no audience in development", map[string]string{"APP_ENV": "development"}, "IAP_AUDIENCE is not set"},
		{"bypass in production", map[string]string{"CRU_IAP_DEV_BYPASS_EMAIL": "dev@example.com", "IAP_AUDIENCE": bootAudience}, "CRU_IAP_DEV_BYPASS_EMAIL is set, and the sign-in bypass is refused unless APP_ENV is development"},
		{"bypass in test", map[string]string{"APP_ENV": "test", "CRU_IAP_DEV_BYPASS_EMAIL": "dev@example.com"}, "refused unless APP_ENV is development"},
		{"bypass with an audience", map[string]string{"APP_ENV": "development", "CRU_IAP_DEV_BYPASS_EMAIL": "dev@example.com", "IAP_AUDIENCE": bootAudience}, "CRU_IAP_DEV_BYPASS_EMAIL is refused"},
		{"bypass on Cloud Run", map[string]string{"APP_ENV": "development", "CRU_IAP_DEV_BYPASS_EMAIL": "dev@example.com", "K_SERVICE": "app"}, "CRU_IAP_DEV_BYPASS_EMAIL is refused"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := maps.Clone(production)
			maps.Copy(env, tc.extra)
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), []string{"serve"}, func(k string) string { return env[k] }, &stdout, &stderr)
			if code != 1 || !strings.Contains(stderr.String(), tc.want) {
				t.Fatalf("exit %d, stderr %q, want exit 1 and %q", code, stderr.String(), tc.want)
			}
			if strings.Contains(stderr.String(), "db:") {
				t.Fatalf("the database was opened before sign-in was checked: %q", stderr.String())
			}
		})
	}
}
