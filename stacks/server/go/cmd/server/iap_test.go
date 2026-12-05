package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/tasks"
	"__CRU_GO_MODULE__/internal/testkit"
	"__CRU_GO_MODULE__/internal/web"
)

// iapApp is the real web app behind iapGate, with no database: enough for
// requests the gate answers, and for files that need no query.
func iapApp(t *testing.T) http.Handler {
	t.Helper()
	app, err := web.New(web.Deps{
		Config: config.Config{Env: config.Test, SessionSecret: "test-secret-test-secret-test-secret-0000"},
		Log:    testkit.Logger(),
		Tasks:  tasks.New(nil, nil),
		Gate:   iapGate{log: testkit.Logger()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func get(t *testing.T, app http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestUpIsAlwaysOpen(t *testing.T) {
	t.Setenv("IAP_AUDIENCE", "")
	t.Setenv("CRU_IAP_DEV_BYPASS_EMAIL", "")

	if rec := get(t, iapApp(t), "/up"); rec.Code != http.StatusOK {
		t.Errorf("GET /up = %d, want 200", rec.Code)
	}
}

func TestEverythingElseNeedsAnAssertionOrTheDevBypass(t *testing.T) {
	t.Setenv("IAP_AUDIENCE", "")
	t.Setenv("CRU_IAP_DEV_BYPASS_EMAIL", "")

	app := iapApp(t)
	for _, path := range []string{"/", "/nope", "/api/tasks", "/static/app.css"} {
		if rec := get(t, app, path); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s = %d, want 401", path, rec.Code)
		}
	}
}

func TestDevBypassNamesTheUser(t *testing.T) {
	t.Setenv("IAP_AUDIENCE", "")
	t.Setenv("CRU_IAP_DEV_BYPASS_EMAIL", "dev@example.com")

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	who, err := iapGate{log: testkit.Logger()}.Who(req)
	if err != nil || who.Email != "dev@example.com" {
		t.Errorf("Who = %+v, %v; want dev@example.com", who, err)
	}
	if rec := get(t, iapApp(t), "/static/app.css"); rec.Code != http.StatusOK {
		t.Errorf("GET /static/app.css with the bypass = %d, want 200", rec.Code)
	}
}

func TestIAPAudienceIgnoresTheDevBypass(t *testing.T) {
	t.Setenv("IAP_AUDIENCE", "/projects/1/global/backendServices/2")
	t.Setenv("CRU_IAP_DEV_BYPASS_EMAIL", "dev@example.com")

	app := iapApp(t)
	if rec := get(t, app, "/"); rec.Code != http.StatusUnauthorized {
		t.Errorf("GET / = %d, want 401", rec.Code)
	}
	if rec := get(t, app, "/up"); rec.Code != http.StatusOK {
		t.Errorf("GET /up = %d, want 200", rec.Code)
	}
}

// TestBootBehindIAP boots the real binary twice. In production a request
// with no IAP assertion gets 401, as a page or as JSON, with an
// iap_rejected log line. On a developer machine the dev bypass signs every
// request in as the named person.
func TestBootBehindIAP(t *testing.T) {
	bin := buildServer(t)

	t.Run("production", func(t *testing.T) {
		env := append(productionEnv(testkit.NewDB(t)), "IAP_AUDIENCE=/projects/000000000000/locations/test-region/services/boot-test")
		p := boot(t, bin, env...)
		status, body, err := httpGet(t.Context(), p.base+"/")
		if err != nil || status != http.StatusUnauthorized || !strings.Contains(body, "Sign-in required</h1>") {
			t.Fatalf("GET / with no sign-in: %d %v\n%s", status, err, body)
		}
		status, body, err = httpGet(t.Context(), p.base+"/api/tasks")
		if err != nil || status != http.StatusUnauthorized || body != `{"error":"Sign-in required"}` {
			t.Fatalf("GET /api/tasks with no sign-in: %d %v\n%s", status, err, body)
		}
		logs := p.stop(t)
		for _, want := range []string{`"msg":"iap_rejected"`, `"reason":"missing_token"`} {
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
		p.stop(t)
	})
}
