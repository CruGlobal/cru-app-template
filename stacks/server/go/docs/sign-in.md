# Sign-in (Cloud Run)

The app has no sign-in page and no passwords. On Cloud Run it sits behind
**Google Identity-Aware Proxy (IAP)**. IAP signs the person in (with Okta) and
adds a signed header, `X-Goog-Iap-Jwt-Assertion`, to every request it lets
through. The app checks that header on every request.

An ECS app has none of this: it has no sign-in at all, and this file is not in
an ECS app. See AGENTS.md.

## The pieces

- `internal/web/gate.go` is the seam: a `web.Gate` says who sent a request.
  The web app asks it on every route that is not public, the 404 page
  included, before the session loads or the handler runs.
- `internal/signin` is the Cloud Run gate. It hands the header to Cru's
  library, `cru-iap` (`cruiap`), which checks the signature against Google's
  published keys (fetched over HTTPS and cached for an hour), the issuer, the
  audience (`IAP_AUDIENCE`), the expiry and the email.
- `cmd/server/gate_iap.go` builds it when `serve` starts.
- `internal/config/config_iap.go` reads the settings.

A request that fails any check gets **401 "Sign-in required"**, as a page or as
JSON under `/api/`, with no session cookie, and the handler never runs. The
reason (`missing_token`, `expired_token`, `audience_mismatch` and so on) goes
to the log as an `iap_rejected` line with the method and the path, never to the
client. The app never trusts the plain `X-Goog-Authenticated-User-Email`
header, which anyone who can reach the app could send.

## Every route needs sign-in unless it says otherwise

A route gets past the gate only with `Public: true` on its row in
`internal/web/routes.go`. Today that is `/up` alone, because the health probe
does not come through IAP. `TestPublicRoutes` (`internal/web/gate_test.go`)
pins that list, so making a route public fails a test until you change the
list on purpose. A new public route is a decision for the owner.

A path that must skip sign-in (a webhook, a call from a scheduler) needs both
halves: an `iap.bypass_paths` entry in the Terraform, and `Public: true` on its
route. It also needs its own credential check, and it never reads who is
signed in.

## Who is signed in

- In a handler: `c.User` (a `web.Identity`: `Email`, lower case, and `Name`,
  often empty).
- Anywhere with the request's context: `web.IdentityFrom(ctx)`.
- On the page: the layout shows the email in the header.

Identity is only the email. "Who may get in" is the Okta group bound in the
Terraform, not app code. There is no user table: an app that needs one keys
it on the email. The session cookie also holds the email, only so that a
session is never carried from one person to the next.

**Sign out** by linking to `/?gcp-iap-mode=CLEAR_LOGIN_COOKIE`. IAP owns the
sign-in cookie.

## Settings

| Variable | Where | What |
| --- | --- | --- |
| `IAP_AUDIENCE` | stage and production | The audience IAP signs for. The Terraform sets it. `serve` refuses to start with neither this nor the bypass. |
| `CRU_IAP_DEV_BYPASS_EMAIL` | your machine only | Every request is signed in as this person, and no header is checked. |
| `CRU_IAP_DEV_BYPASS_NAME` | your machine only | That person's display name (optional). |

## Running it on your machine

Copy `.env.development.example` to `.env.development` (git ignores it) and
set `CRU_IAP_DEV_BYPASS_EMAIL` to your own email. `bin/task run` then signs every
request in as you, and the app logs a warning at start while the bypass is
on. The app reads `.env.development` itself when it starts (only on your
machine: `.dockerignore` keeps the file out of the image).

The server **refuses to start** with the bypass set unless all of these hold:
`APP_ENV` is `development` (the image sets `production`), `IAP_AUDIENCE` is
not set, no Cloud Run marker (`K_SERVICE` and the like) is set, and the value
is an email address. Without the bypass and without `IAP_AUDIENCE`, it refuses
to start too. There is no setting that turns sign-in off.

## Tests

No test reaches Google. `internal/signin/signinfake` is a fake Google with its
own key: it signs real tokens, and the real checks run on them.

- `internal/signin/signin_test.go`: one refusal per reason, and the bypass
  rules.
- `internal/web/gate_test.go` and `internal/web/gate_iap_test.go`: every route
  but the public ones answers 401 to a stranger, bad tokens are refused
  through the whole app, the page shows who is signed in, and a session is
  not carried between people.
- `cmd/server/gate_iap_test.go`: the real binary refuses to serve without
  sign-in, and behind IAP it answers `/up` and gives a stranger 401.

In a web test, `webtest.New(t)` signs every request in as
`webtest.DefaultUser`. `h.As("sam@example.com")` is a second browser signed in
as someone else, and `h.As("")` is a stranger.

## Not proven here

The tests use a fake key set. Before the first real users, sign in on stage and
read the `iap_rejected` log lines: `audience_mismatch` there means
`IAP_AUDIENCE` has the wrong shape (see the `cru-iap` README).
