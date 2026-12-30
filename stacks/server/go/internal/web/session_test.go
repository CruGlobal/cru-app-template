package web

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"__CRU_GO_MODULE__/internal/web/views"
)

const testSecret = "test-secret-test-secret-test-secret-0000"

func codec(t *testing.T, secret string) *SessionCodec {
	t.Helper()
	c, err := NewSessionCodec(secret, true)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// roundTrip saves s and returns a request carrying the cookie it set, or
// nil when no cookie was set.
func roundTrip(t *testing.T, c *SessionCodec, s *Session) *http.Request {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := c.Save(rec, s); err != nil {
		t.Fatal(err)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		return nil
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.AddCookie(cookies[0])
	return req
}

// The values TestSessionRoundTrip stores are long markers, so the check
// that the sealed cookie does not reveal them cannot pass or fail by chance:
// a short value such as "42" turns up in random base64 now and then.
const (
	sessionMarker = "user-marker-7f3c9a1e5b2d4086"
	flashMarker   = "flash-marker-c41e8b07d95a2f63"
)

func TestSessionRoundTrip(t *testing.T) {
	c := codec(t, testSecret)
	s := c.Load(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	s.Set("user_id", sessionMarker)
	s.AddFlash(views.FlashNotice, flashMarker)
	req := roundTrip(t, c, s)
	if req == nil {
		t.Fatal("no cookie was set")
	}
	cookie, err := req.Cookie(SessionCookie)
	if err != nil {
		t.Fatal(err)
	}
	// Neither the cookie's text nor its decoded bytes hold a stored value.
	raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		t.Fatalf("the cookie is not base64url: %v", err)
	}
	for _, marker := range []string{sessionMarker, flashMarker} {
		if strings.Contains(cookie.Value, marker) || bytes.Contains(raw, []byte(marker)) {
			t.Fatalf("the cookie value reveals %q", marker)
		}
	}

	got := c.Load(req)
	if got.Get("user_id") != sessionMarker {
		t.Fatalf("user_id: %q", got.Get("user_id"))
	}
	flashes := got.TakeFlashes()
	if len(flashes) != 1 || flashes[0] != (views.Flash{Kind: views.FlashNotice, Message: flashMarker}) {
		t.Fatalf("flashes: %+v", flashes)
	}
	if again := got.TakeFlashes(); again != nil {
		t.Fatalf("a flash was taken twice: %+v", again)
	}
}

func TestSessionCookieFlags(t *testing.T) {
	c := codec(t, testSecret)
	s := &Session{}
	s.Set("k", "v")
	rec := httptest.NewRecorder()
	if err := c.Save(rec, s); err != nil {
		t.Fatal(err)
	}
	cookie := rec.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatalf("cookie flags: %+v", cookie)
	}
}

func TestSessionRefusesWhatItDidNotSeal(t *testing.T) {
	c := codec(t, testSecret)
	s := &Session{}
	s.Set("user_id", "42")
	req := roundTrip(t, c, s)
	if req == nil {
		t.Fatal("no cookie was set")
	}
	cookie, err := req.Cookie(SessionCookie)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("another key", func(t *testing.T) {
		if got := codec(t, strings.Repeat("x", 40)).Load(req); got.Get("user_id") != "" {
			t.Fatal("a cookie sealed with another secret opened")
		}
	})
	t.Run("changed value", func(t *testing.T) {
		last := cookie.Value[len(cookie.Value)-1]
		flipped := byte('A')
		if last == 'A' {
			flipped = 'B'
		}
		bad := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		bad.AddCookie(&http.Cookie{Name: SessionCookie, Value: cookie.Value[:len(cookie.Value)-1] + string(flipped)})
		if got := c.Load(bad); got.Get("user_id") != "" {
			t.Fatal("a changed cookie opened")
		}
	})
	t.Run("garbage", func(t *testing.T) {
		for _, value := range []string{"", "x", "not base64 !!", strings.Repeat("A", 10)} {
			bad := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			bad.AddCookie(&http.Cookie{Name: SessionCookie, Value: value})
			if got := c.Load(bad); got == nil || got.Get("user_id") != "" {
				t.Fatalf("garbage %q gave a session with data", value)
			}
		}
	})
	t.Run("expired", func(t *testing.T) {
		later := codec(t, testSecret)
		later.now = func() time.Time { return time.Now().Add(sessionTTL + time.Minute) }
		if got := later.Load(req); got.Get("user_id") != "" {
			t.Fatal("an expired session opened")
		}
	})
}

func TestSessionSaveOnlyWhenChanged(t *testing.T) {
	c := codec(t, testSecret)
	if req := roundTrip(t, c, &Session{}); req != nil {
		t.Fatal("an untouched session set a cookie")
	}
	// Emptying a session that came from a cookie deletes the cookie.
	s := &Session{}
	s.Set("k", "v")
	loaded := c.Load(roundTrip(t, c, s))
	loaded.Clear()
	rec := httptest.NewRecorder()
	if err := c.Save(rec, loaded); err != nil {
		t.Fatal(err)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge >= 0 {
		t.Fatalf("clearing a session must delete its cookie, got %+v", cookies)
	}
}

func TestSessionOverFourKilobytesIsAnError(t *testing.T) {
	c := codec(t, testSecret)
	s := &Session{}
	s.Set("blob", strings.Repeat("x", 5000))
	if err := c.Save(httptest.NewRecorder(), s); err == nil {
		t.Fatal("a 5 KB session was saved")
	}
}
