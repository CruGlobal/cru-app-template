package webtest

import (
	"log/slog"
	"net/http"
	"testing"

	"github.com/CruGlobal/cru-iap/cruiap"

	"__CRU_GO_MODULE__/internal/signin"
	"__CRU_GO_MODULE__/internal/signin/signinfake"
	"__CRU_GO_MODULE__/internal/web"
)

// signIn is the Cloud Run half of the harness: the app's real sign-in
// check (internal/signin) behind a fake Google, so every request a test
// sends carries a real signed IAP token and the real checks run on it.
// bin/use-stack keeps this file for Cloud Run; ECS gets gate_open.go.
type signIn struct {
	// Google is the fake IAP that signs the harness's tokens. Google.Sign
	// builds a token the app must refuse.
	Google *signinfake.Google
}

// newSignIn builds the fake Google and the real gate that trusts it.
func newSignIn(t *testing.T, log *slog.Logger) (signIn, web.Gate) {
	t.Helper()
	google := signinfake.New(t)
	v, err := signin.New(signin.Options{Audience: signinfake.Audience, Keys: google, Log: log})
	if err != nil {
		t.Fatalf("webtest: sign-in: %v", err)
	}
	return signIn{Google: google}, v
}

// sign gives req a fresh IAP token for email.
func (s signIn) sign(req *http.Request, email string) {
	req.Header.Set(cruiap.Header, s.Google.Token(email))
}
