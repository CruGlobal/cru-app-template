// Package signin answers one question: who sent this request?
//
// The app sits behind Google Identity-Aware Proxy (IAP). IAP signs the
// person in and adds a signed header, X-Goog-Iap-Jwt-Assertion, to every
// request it lets through. This package checks that header on every request
// with Cru's own library (github.com/CruGlobal/cru-iap/cruiap): the
// signature against Google's published keys (fetched over HTTPS and cached
// for an hour), the issuer, the audience (IAP_AUDIENCE) and the expiry. A
// request with no header, or one that fails any check, is refused. The app
// has no sign-in page and no password: nothing here can be looser than IAP.
//
// The outside system is Google's key set. It sits behind cruiap.KeySource,
// and tests use the fake in signinfake, which signs real tokens with its own
// key. No test reaches Google.
//
// The development bypass (CRU_IAP_DEV_BYPASS_EMAIL) signs every request in
// as one named person without any header. New refuses it unless the app runs
// in development and has no IAP_AUDIENCE.
//
// A Verifier is a web.Gate: cmd/server hands it to the web app, which asks it
// about every request that is not public.
package signin

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/CruGlobal/cru-iap/cruiap"

	"__CRU_GO_MODULE__/internal/web"
)

// Identity is the signed-in person. It is web's own type, so the web app
// and its handlers see exactly what Verify returned.
type Identity = web.Identity

// RefusedError says a request is not signed in. Reason is a short word from
// cruiap's list (missing_token, expired_token, audience_mismatch,
// "signature_error:..." and so on). It goes in the log, never to the client.
type RefusedError struct {
	Reason string
}

func (e *RefusedError) Error() string { return "signin: refused: " + e.Reason }

// Options is what New needs.
type Options struct {
	// Audience is IAP_AUDIENCE: the resource path IAP signs tokens for. A
	// token for any other audience is refused.
	Audience string
	// Keys is where Google's public keys come from. nil means Google's
	// published key set. Tests pass signinfake.Google.
	Keys cruiap.KeySource
	// Now is the clock. nil means time.Now.
	Now func() time.Time
	// DevEmail is CRU_IAP_DEV_BYPASS_EMAIL. When set, every request is
	// signed in as this person and no header is checked.
	DevEmail string
	// DevName is the bypass person's display name (optional).
	DevName string
	// Development says the app runs in development. The bypass is refused
	// everywhere else.
	Development bool
	Log         *slog.Logger
}

// Verifier checks requests. Build it with New.
type Verifier struct {
	audience string
	keys     cruiap.KeySource
	now      func() time.Time
	log      *slog.Logger
	// dev is the bypass identity, nil when the bypass is off.
	dev *Identity
}

// New builds the Verifier. It fails when the settings would leave the app
// open or unable to sign anyone in:
//
//   - a bypass email outside development;
//   - a bypass email together with an audience (a deploy set up for IAP
//     must check the header);
//   - neither an audience nor a bypass.
func New(o Options) (*Verifier, error) {
	if o.Log == nil {
		return nil, errors.New("signin: Options needs Log")
	}
	v := &Verifier{audience: o.Audience, keys: o.Keys, now: o.Now, log: o.Log}
	if v.now == nil {
		v.now = time.Now
	}
	switch {
	case o.DevEmail != "" && !o.Development:
		return nil, errors.New("signin: " + cruiap.DevBypassEmailVar + " is refused outside development")
	case o.DevEmail != "" && o.Audience != "":
		return nil, errors.New("signin: " + cruiap.DevBypassEmailVar + " is refused when IAP_AUDIENCE is set")
	case o.DevEmail != "":
		v.dev = &Identity{Email: o.DevEmail, Name: o.DevName}
		o.Log.Warn("sign-in bypass is ON: every request is signed in as one person and no IAP header is checked",
			"acting_as", o.DevEmail, "to_turn_off", "unset "+cruiap.DevBypassEmailVar)
	case o.Audience == "":
		return nil, errors.New("signin: IAP_AUDIENCE is not set (on a developer machine, set " + cruiap.DevBypassEmailVar + " instead)")
	}
	return v, nil
}

// Who implements web.Gate. It is Verify, plus the refusal's log line: the
// message iap_rejected with the reason, the method and the path (never the
// query string). The client is told none of it.
func (v *Verifier) Who(r *http.Request) (web.Identity, error) {
	id, err := v.Verify(r)
	if err != nil {
		reason := cruiap.ReasonUnexpectedError
		var refused *RefusedError
		if errors.As(err, &refused) {
			reason = refused.Reason
		}
		v.log.WarnContext(r.Context(), "iap_rejected", "reason", reason, "method", r.Method, "path", r.URL.Path)
		return web.Identity{}, err
	}
	return id, nil
}

// Verify returns who sent r, or a *RefusedError. It keeps nothing between
// calls: every request is checked on its own header.
func (v *Verifier) Verify(r *http.Request) (Identity, error) {
	if v.dev != nil {
		return *v.dev, nil
	}
	opts := []cruiap.Option{
		cruiap.WithAudience(v.audience),
		cruiap.WithClock(v.now),
		cruiap.WithLogger(v.log),
	}
	if v.keys != nil {
		opts = append(opts, cruiap.WithKeySource(v.keys))
	}
	res := cruiap.VerifyRequest(r.Context(), r, opts...)
	if !res.OK || res.Email == "" {
		reason := res.Reason
		if reason == "" || res.OK {
			reason = cruiap.ReasonUnexpectedError
		}
		return Identity{}, &RefusedError{Reason: reason}
	}
	return Identity{Email: res.Email, Name: res.Name}, nil
}
