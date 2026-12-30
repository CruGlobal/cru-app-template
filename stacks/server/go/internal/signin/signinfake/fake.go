// Package signinfake is the fake Google that tests use for sign-in. It has
// its own signing key and hands the public half out through the same seam
// the real key set comes through (cruiap.KeySource), so a test signs a real
// token and the real checks run on it: signature, issuer, audience, expiry.
// Nothing here touches the network.
package signinfake

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/CruGlobal/cru-iap/cruiap"
)

// Audience is the IAP audience the fake signs for. It has the shape of a
// real one and names nothing real.
const Audience = "/projects/000000000000/locations/test-region/services/test-service"

// KeyID is the key id in the header of every token the fake signs.
const KeyID = "fake-key-1"

// Google is a fake IAP: Token signs an assertion, KeyFor answers the public
// key. Set Err to make the key set unreachable.
type Google struct {
	// Err, when set, is what KeyFor returns: Google's key set is down.
	Err error

	tb  testing.TB
	key *ecdsa.PrivateKey
}

var _ cruiap.KeySource = (*Google)(nil)

// New makes a fake with a fresh key.
func New(tb testing.TB) *Google {
	tb.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		tb.Fatalf("signinfake: make a key: %v", err)
	}
	return &Google{tb: tb, key: key}
}

// KeyFor implements cruiap.KeySource.
func (g *Google) KeyFor(_ context.Context, kid string) (*ecdsa.PublicKey, error) {
	if g.Err != nil {
		return nil, g.Err
	}
	if kid != KeyID {
		return nil, errors.Join(cruiap.ErrUnknownKid, errors.New("signinfake: no key "+kid))
	}
	return &g.key.PublicKey, nil
}

// Claims is what IAP puts in a token for email: valid for ten minutes, for
// Audience, from IAP's issuer. A test changes one claim to build a token the
// app must refuse.
func (g *Google) Claims(email string) map[string]any {
	now := time.Now()
	return map[string]any{
		"iss":   cruiap.IAPIssuer,
		"aud":   Audience,
		"iat":   now.Unix(),
		"exp":   now.Add(10 * time.Minute).Unix(),
		"sub":   "accounts.google.com:fake-subject",
		"email": email,
	}
}

// Token is a valid signed assertion for email.
func (g *Google) Token(email string) string {
	g.tb.Helper()
	return g.Sign(g.Claims(email))
}

// Sign signs claims as IAP does: ES256, with KeyID in the header.
func (g *Google) Sign(claims map[string]any) string {
	g.tb.Helper()
	return g.SignWithHeader(map[string]any{"alg": "ES256", "kid": KeyID, "typ": "JWT"}, claims)
}

// SignWithHeader signs claims under a header the test chose, for tokens
// with the wrong algorithm or an unknown key id.
func (g *Google) SignWithHeader(header, claims map[string]any) string {
	g.tb.Helper()
	headerJSON, err := json.Marshal(header)
	if err != nil {
		g.tb.Fatalf("signinfake: header: %v", err)
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		g.tb.Fatalf("signinfake: claims: %v", err)
	}
	input := encode(headerJSON) + "." + encode(claimsJSON)
	digest := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, g.key, digest[:])
	if err != nil {
		g.tb.Fatalf("signinfake: sign: %v", err)
	}
	// A JWS signature is r and s side by side, 32 bytes each.
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return input + "." + encode(sig)
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
