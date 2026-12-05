package web_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/CruGlobal/cru-iap/cruiap"

	"__CRU_GO_MODULE__/internal/signin/signinfake"
	"__CRU_GO_MODULE__/internal/web/webtest"
)

// TestSignInIsRefused sends tokens that must not get in, one per reason,
// through the whole app behind the real IAP check. internal/signin has the
// longer list. (bin/use-stack keeps this file for Cloud Run only.)
func TestSignInIsRefused(t *testing.T) {
	h := webtest.New(t)
	impostor := signinfake.New(t) // another key under the same key id
	with := func(claim string, value any) string {
		claims := h.Google.Claims(webtest.DefaultUser)
		claims[claim] = value
		return h.Google.Sign(claims)
	}
	cases := map[string][]string{
		"missing header": nil,
		"empty header":   {""},
		"bad signature":  {impostor.Token(webtest.DefaultUser)},
		"wrong audience": {with("aud", "/projects/000000000000/locations/test-region/services/another-app")},
		"expired":        {with("exp", time.Now().Add(-time.Second).Unix())},
		"wrong issuer":   {with("iss", "https://accounts.example.com")},
		"two headers":    {h.Google.Token(webtest.DefaultUser), h.Google.Token(webtest.DefaultUser)},
	}
	for name, tokens := range cases {
		t.Run(name, func(t *testing.T) {
			stranger := h.As("")
			header := http.Header{}
			for _, token := range tokens {
				header.Add(cruiap.Header, token)
			}
			for _, path := range []string{"/", "/api/tasks", "/static/app.css"} {
				if res := stranger.Do(http.MethodGet, path, nil, header); res.Status != http.StatusUnauthorized {
					t.Errorf("GET %s: status %d, want 401", path, res.Status)
				}
			}
		})
	}
	// The same requests with a good token get in.
	for _, path := range []string{"/", "/api/tasks", "/static/app.css"} {
		if res := h.Get(path); res.Status != http.StatusOK {
			t.Errorf("GET %s signed in: status %d, want 200", path, res.Status)
		}
	}
}
