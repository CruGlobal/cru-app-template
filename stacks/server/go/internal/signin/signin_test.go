package signin_test

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CruGlobal/cru-iap/cruiap"

	"__CRU_GO_MODULE__/internal/signin"
	"__CRU_GO_MODULE__/internal/signin/signinfake"
	"__CRU_GO_MODULE__/internal/testkit"
	"__CRU_GO_MODULE__/internal/web"
)

// A Verifier is the gate the web app asks.
var _ web.Gate = (*signin.Verifier)(nil)

func newVerifier(t *testing.T, google *signinfake.Google) *signin.Verifier {
	t.Helper()
	v, err := signin.New(signin.Options{Audience: signinfake.Audience, Keys: google, Log: testkit.Logger()})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func request(t *testing.T, tokens ...string) *http.Request {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	for _, token := range tokens {
		r.Header.Add(cruiap.Header, token)
	}
	return r
}

func TestVerifyAcceptsASignedToken(t *testing.T) {
	google := signinfake.New(t)
	claims := google.Claims("Pat.Lee@Example.com")
	claims["name"] = " Pat Lee "
	id, err := newVerifier(t, google).Verify(request(t, google.Sign(claims)))
	if err != nil {
		t.Fatal(err)
	}
	if id != (signin.Identity{Email: "pat.lee@example.com", Name: "Pat Lee"}) {
		t.Fatalf("identity: %+v", id)
	}
}

// TestVerifyRefuses has one row per reason a request is turned away. Every
// row is a token Google really signed or a request with no usable token, so
// the checks that run are the real ones.
func TestVerifyRefuses(t *testing.T) {
	google := signinfake.New(t)
	other := signinfake.New(t) // same key id, another key: a forged signature
	valid := google.Token("pat@example.com")
	change := func(claim string, value any) string {
		claims := google.Claims("pat@example.com")
		if value == nil {
			delete(claims, claim)
		} else {
			claims[claim] = value
		}
		return google.Sign(claims)
	}
	// The payload of one valid token under the signature of another.
	parts := strings.Split(valid, ".")
	swapped := strings.Split(change("email", "boss@example.com"), ".")
	tampered := parts[0] + "." + swapped[1] + "." + parts[2]

	cases := []struct {
		name   string
		tokens []string
		want   string
	}{
		{"no header", nil, cruiap.ReasonMissingToken},
		{"blank header", []string{"  "}, cruiap.ReasonMissingToken},
		{"two headers", []string{valid, valid}, cruiap.ReasonMissingToken},
		{"not a token", []string{"hello"}, cruiap.ReasonSignatureError},
		{"signed by another key", []string{other.Token("pat@example.com")}, cruiap.ReasonSignatureError},
		{"payload changed after signing", []string{tampered}, cruiap.ReasonSignatureError},
		{"unknown key id", []string{google.SignWithHeader(map[string]any{"alg": "ES256", "kid": "nope"}, google.Claims("pat@example.com"))}, cruiap.ReasonSignatureError},
		{"algorithm none", []string{google.SignWithHeader(map[string]any{"alg": "none", "kid": signinfake.KeyID}, google.Claims("pat@example.com"))}, cruiap.ReasonVerificationError},
		{"wrong audience", []string{change("aud", "/projects/000000000000/locations/test-region/services/another-app")}, cruiap.ReasonAudienceMismatch},
		{"wrong issuer", []string{change("iss", "https://accounts.example.com")}, cruiap.ReasonIssuerMismatch},
		{"expired", []string{change("exp", time.Now().Add(-time.Minute).Unix())}, cruiap.ReasonExpiredToken},
		{"no expiry", []string{change("exp", nil)}, cruiap.ReasonMissingExp},
		{"no email", []string{change("email", nil)}, cruiap.ReasonMissingEmail},
		{"email is not an address", []string{change("email", "principal://example/subject/pat")}, cruiap.ReasonMalformedSubject},
	}
	v := newVerifier(t, google)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id, err := v.Verify(request(t, tc.tokens...))
			var refused *signin.RefusedError
			if !errors.As(err, &refused) {
				t.Fatalf("want a RefusedError, got identity %+v and error %v", id, err)
			}
			if !strings.HasPrefix(refused.Reason, tc.want) {
				t.Fatalf("reason %q, want %q", refused.Reason, tc.want)
			}
			if id != (signin.Identity{}) {
				t.Fatalf("a refused request still got an identity: %+v", id)
			}
		})
	}
}

// When Google's key set cannot be read, nobody is signed in.
func TestVerifyRefusesWhenTheKeySetIsDown(t *testing.T) {
	google := signinfake.New(t)
	token := google.Token("pat@example.com")
	google.Err = errors.New("no route to host")
	_, err := newVerifier(t, google).Verify(request(t, token))
	var refused *signin.RefusedError
	if !errors.As(err, &refused) || !strings.HasPrefix(refused.Reason, cruiap.ReasonVerificationError) {
		t.Fatalf("want verification_error, got %v", err)
	}
}

// A token is judged by the clock at the time of the request.
func TestVerifyUsesTheClock(t *testing.T) {
	google := signinfake.New(t)
	token := google.Token("pat@example.com")
	later := func() time.Time { return time.Now().Add(time.Hour) }
	v, err := signin.New(signin.Options{Audience: signinfake.Audience, Keys: google, Now: later, Log: testkit.Logger()})
	if err != nil {
		t.Fatal(err)
	}
	var refused *signin.RefusedError
	if _, err := v.Verify(request(t, token)); !errors.As(err, &refused) || refused.Reason != cruiap.ReasonExpiredToken {
		t.Fatalf("an hour later the token must be expired, got %v", err)
	}
}

func TestDevBypass(t *testing.T) {
	log := testkit.Logger()
	v, err := signin.New(signin.Options{DevEmail: "dev@example.com", DevName: "Dev", Development: true, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	id, err := v.Verify(request(t))
	if err != nil || id != (signin.Identity{Email: "dev@example.com", Name: "Dev"}) {
		t.Fatalf("bypass in development: %+v %v", id, err)
	}

	refused := []struct {
		name string
		opts signin.Options
		want string
	}{
		{"outside development", signin.Options{DevEmail: "dev@example.com", Log: log}, "outside development"},
		{"with an audience", signin.Options{DevEmail: "dev@example.com", Development: true, Audience: signinfake.Audience, Log: log}, "IAP_AUDIENCE is set"},
		{"nothing set", signin.Options{Development: true, Log: log}, "IAP_AUDIENCE is not set"},
		{"nothing set in production", signin.Options{Log: log}, "IAP_AUDIENCE is not set"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := signin.New(tc.opts); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error holding %q, got %v", tc.want, err)
			}
		})
	}
}

// TestWhoLogsTheRefusal: as a web.Gate, a refusal is one iap_rejected log
// line with the reason, the method and the path, and no query string. A
// request that gets in logs nothing.
func TestWhoLogsTheRefusal(t *testing.T) {
	google := signinfake.New(t)
	var logs bytes.Buffer
	v, err := signin.New(signin.Options{Audience: signinfake.Audience, Keys: google, Log: slog.New(slog.NewJSONHandler(&logs, nil))})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/tasks?secret=x", nil)
	var refused *signin.RefusedError
	if id, err := v.Who(r); !errors.As(err, &refused) || id != (web.Identity{}) {
		t.Fatalf("Who with no header: %+v %v", id, err)
	}
	for _, want := range []string{`"msg":"iap_rejected"`, `"reason":"missing_token"`, `"method":"POST"`, `"path":"/tasks"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the log line lacks %s:\n%s", want, logs.String())
		}
	}
	if strings.Contains(logs.String(), "secret") {
		t.Errorf("the log line holds the query string:\n%s", logs.String())
	}

	logs.Reset()
	id, err := v.Who(request(t, google.Token("pat@example.com")))
	if err != nil || id.Email != "pat@example.com" {
		t.Fatalf("Who with a good token: %+v %v", id, err)
	}
	if strings.Contains(logs.String(), "iap_rejected") {
		t.Errorf("a request that got in was logged as refused:\n%s", logs.String())
	}
}
