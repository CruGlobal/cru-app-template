package web

import (
	"context"
	"net/http"
)

// Identity is the person who sent a request.
type Identity struct {
	// Email is lower case. It is the only thing to key a user on.
	Email string
	// Name is for display and is often empty.
	Name string
}

// Gate says who sent a request. It is the one seam sign-in plugs into: New
// asks it on every route the table does not mark Public, the catch-all 404
// included, before the session is loaded or the handler runs.
//
// Who returns the person, or an error to refuse the request. A refused
// request gets 401 "Sign-in required" in the route's own shape (a page or
// JSON), no session cookie, and never reaches the handler. The reason is the
// Gate's to log; the client is told none of it.
//
// Who must never let a request through because a header is missing or a
// setting is unset. An app with nothing in front that signs people in says
// so with NoSignIn, on purpose.
type Gate interface {
	Who(r *http.Request) (Identity, error)
}

// NoSignIn is the Gate of an app with no sign-in at all: every request
// passes, signed in as nobody. ECS uses it, because it has no IAP in front.
type NoSignIn struct{}

// Who implements Gate.
func (NoSignIn) Who(*http.Request) (Identity, error) { return Identity{}, nil }

type identityKey struct{}

// WithIdentity returns ctx carrying the signed-in person.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// IdentityFrom returns the signed-in person the gate put in ctx. ok is false
// on a public route, under NoSignIn, and anywhere outside a request.
func IdentityFrom(ctx context.Context) (id Identity, ok bool) {
	id, ok = ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// sessionUserKey is the session value that holds the signed-in email.
const sessionUserKey = "user_email"

// requireSignIn wraps every route, adapter-style or raw, with the Gate. A
// route marked Public passes straight through. For every other route the
// Gate must name who sent the request; that person is put in the request
// context for the handler. A refusal is answered 401 and the handler never
// runs.
func (a *App) requireSignIn(rt Route, next http.Handler) http.Handler {
	if rt.Public {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, err := a.gate.Who(r)
		if err != nil {
			kind := rt.Kind
			if rt.Path == "" {
				kind = kindOf(r.URL.Path)
			}
			a.writeError(w, r, kind, Error(http.StatusUnauthorized, "Sign-in required"))
			return
		}
		if who.Email != "" {
			r = r.WithContext(WithIdentity(r.Context(), who))
		}
		next.ServeHTTP(w, r)
	})
}

// bindSession ties the session cookie to the signed-in person. Who a
// request is from always comes from the Gate on that same request, never
// from the cookie. The email in the cookie is only there so a session is
// never carried from one person to the next: when the two differ, the old
// session is thrown away.
func bindSession(s *Session, who Identity) {
	if s.Get(sessionUserKey) == who.Email {
		return
	}
	s.Clear()
	s.Set(sessionUserKey, who.Email)
}
