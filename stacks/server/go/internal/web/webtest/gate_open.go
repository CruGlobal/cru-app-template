package webtest

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"__CRU_GO_MODULE__/internal/web"
)

// signIn is the ECS half of the harness. The app itself has no sign-in on
// ECS (cmd/server/gate_open.go), but the web layer's gate is the same on
// both runtimes, so its tests still need a request that is refused: a fake
// Gate stands in, and a request is from whoever the harness says.
// bin/use-stack keeps this file for ECS; Cloud Run gets gate_iap.go.
type signIn struct{}

// userHeader carries Harness.User to the fake Gate. Only the harness's own
// client sends it, and only the fake Gate reads it.
const userHeader = "X-Webtest-User"

// errNotSignedIn is the fake Gate's refusal.
var errNotSignedIn = errors.New("webtest: no user")

// fakeGate is the fake Gate.
type fakeGate struct{}

func (fakeGate) Who(r *http.Request) (web.Identity, error) {
	email := r.Header.Get(userHeader)
	if email == "" {
		return web.Identity{}, errNotSignedIn
	}
	return web.Identity{Email: strings.ToLower(email)}, nil
}

// newSignIn returns the fake Gate.
func newSignIn(t *testing.T, _ *slog.Logger) (signIn, web.Gate) {
	t.Helper()
	return signIn{}, fakeGate{}
}

// sign marks req as sent by email.
func (signIn) sign(req *http.Request, email string) {
	req.Header.Set(userHeader, email)
}
