package web

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"__CRU_GO_MODULE__/internal/web/views"
)

// The session is one sealed cookie (AES-256-GCM), with no server-side store:
// nothing to migrate, clean up or share between instances. The cost is that
// a session cannot be ended from the server before it expires and must stay
// under 4 KB, so keep ids in it, not data. It is a Go-native format on
// purpose: users sign in again at a switch from an old app.

const (
	// SessionCookie is the cookie's name.
	SessionCookie = "app_session"
	// sessionTTL is how long a session lasts after its last change.
	sessionTTL = 12 * time.Hour
	// maxCookieLen is the largest cookie value browsers are sure to keep.
	maxCookieLen = 4096
)

// Session is one request's view of the session cookie: string values plus
// the flash messages waiting for the next page.
type Session struct {
	values  map[string]string
	flashes []views.Flash
	// fromCookie is true when the request carried a session that opened.
	fromCookie bool
	dirty      bool
}

// Get returns a value, or "" when it is not set.
func (s *Session) Get(key string) string { return s.values[key] }

// Set stores a value.
func (s *Session) Set(key, value string) {
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[key] = value
	s.dirty = true
}

// Delete removes a value.
func (s *Session) Delete(key string) {
	if _, ok := s.values[key]; ok {
		delete(s.values, key)
		s.dirty = true
	}
}

// Clear empties the session (sign-out).
func (s *Session) Clear() {
	s.values = nil
	s.flashes = nil
	s.dirty = true
}

// AddFlash queues a message for the next page that renders the layout.
func (s *Session) AddFlash(kind views.FlashKind, message string) {
	s.flashes = append(s.flashes, views.Flash{Kind: kind, Message: message})
	s.dirty = true
}

// TakeFlashes returns the waiting messages and removes them from the
// session, so each is shown once.
func (s *Session) TakeFlashes() []views.Flash {
	if len(s.flashes) == 0 {
		return nil
	}
	out := s.flashes
	s.flashes = nil
	s.dirty = true
	return out
}

func (s *Session) empty() bool { return len(s.values) == 0 && len(s.flashes) == 0 }

// sessionPayload is the JSON inside the sealed cookie.
type sessionPayload struct {
	Values  map[string]string `json:"v,omitempty"`
	Flashes []views.Flash     `json:"f,omitempty"`
	Expires int64             `json:"e"`
}

// SessionCodec seals and opens the session cookie.
type SessionCodec struct {
	aead   cipher.AEAD
	secure bool
	now    func() time.Time
}

// NewSessionCodec derives the cookie key from secret (HKDF over SHA-256).
// secure sets the cookie's Secure flag: true everywhere but local http.
func NewSessionCodec(secret string, secure bool) (*SessionCodec, error) {
	key, err := hkdf.Key(sha256.New, []byte(secret), nil, "session cookie v1", 32)
	if err != nil {
		return nil, fmt.Errorf("web: session key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("web: session key: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("web: session key: %w", err)
	}
	return &SessionCodec{aead: aead, secure: secure, now: time.Now}, nil
}

// Load reads the request's session. A missing, forged, damaged or expired
// cookie is an empty session, never an error.
func (c *SessionCodec) Load(r *http.Request) *Session {
	s := &Session{}
	cookie, err := r.Cookie(SessionCookie)
	if err != nil {
		return s
	}
	plain, ok := c.open(cookie.Value)
	if !ok {
		return s
	}
	var p sessionPayload
	if json.Unmarshal(plain, &p) != nil || c.now().Unix() >= p.Expires {
		return s
	}
	s.values, s.flashes, s.fromCookie = p.Values, p.Flashes, true
	return s
}

// Save writes the session cookie when the session changed: a fresh sealed
// value, or a delete when the session is now empty.
func (c *SessionCodec) Save(w http.ResponseWriter, s *Session) error {
	if !s.dirty {
		return nil
	}
	cookie := &http.Cookie{ //nolint:gosec // G124: Secure is c.secure (off only for local http); HttpOnly and SameSite are set
		Name:     SessionCookie,
		Path:     "/",
		HttpOnly: true,
		Secure:   c.secure,
		SameSite: http.SameSiteLaxMode,
	}
	if s.empty() {
		if !s.fromCookie {
			return nil
		}
		cookie.MaxAge = -1
		http.SetCookie(w, cookie)
		return nil
	}
	plain, err := json.Marshal(sessionPayload{Values: s.values, Flashes: s.flashes, Expires: c.now().Add(sessionTTL).Unix()})
	if err != nil {
		return fmt.Errorf("web: encode session: %w", err)
	}
	value, err := c.seal(plain)
	if err != nil {
		return err
	}
	if len(value) > maxCookieLen {
		return errors.New("web: the session is over 4 KB; store ids in it, not data")
	}
	cookie.Value = value
	cookie.MaxAge = int(sessionTTL / time.Second)
	http.SetCookie(w, cookie)
	return nil
}

// seal returns base64url(nonce + ciphertext), bound to the cookie's name.
func (c *SessionCodec) seal(plain []byte) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("web: session nonce: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(c.aead.Seal(nonce, nonce, plain, []byte(SessionCookie))), nil
}

// open undoes seal; false for anything this key did not seal. The decoding
// is strict, so a value is refused unless it is byte for byte one that seal
// could have written: plain base64 decoding ignores the spare bits of the
// last character, and a cookie changed only there would still open.
func (c *SessionCodec) open(value string) ([]byte, bool) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || len(raw) < c.aead.NonceSize() {
		return nil, false
	}
	n := c.aead.NonceSize()
	plain, err := c.aead.Open(nil, raw[:n], raw[n:], []byte(SessionCookie))
	if err != nil {
		return nil, false
	}
	return plain, true
}
