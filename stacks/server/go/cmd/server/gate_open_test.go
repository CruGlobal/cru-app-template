package main

import (
	"net/http"
	"strings"
	"testing"

	"__CRU_GO_MODULE__/internal/testkit"
)

// gateEnv is what the platform adds for sign-in: on ECS, nothing.
func gateEnv() []string { return nil }

// TestBootWithNoSignIn: on ECS nothing in front signs people in, so the
// app's pages answer a request that carries no sign-in at all, and name
// nobody. (bin/use-stack keeps this file for ECS only; Cloud Run has
// gate_iap_test.go.)
func TestBootWithNoSignIn(t *testing.T) {
	bin := buildServer(t)
	p := boot(t, bin, productionEnv(testkit.NewDB(t))...)
	status, body, err := httpGet(t.Context(), p.base+"/")
	if err != nil || status != http.StatusOK || !strings.Contains(body, "<h1>Tasks</h1>") || strings.Contains(body, `<span class="user">`) {
		t.Fatalf("GET / with no sign-in: %d %v\n%s", status, err, body)
	}
	status, body, err = httpGet(t.Context(), p.base+"/api/tasks")
	if err != nil || status != http.StatusOK {
		t.Fatalf("GET /api/tasks with no sign-in: %d %v\n%s", status, err, body)
	}
	p.stop(t)
}
