# Error reports

The app sends its errors to Flightdeck through the official Rollbar SDK,
`github.com/rollbar/rollbar-go`. It is already wired in: there is nothing to
set up in the code. `internal/errreport` is the one package that imports the
SDK (the linter refuses it anywhere else).

## Settings

`internal/config` reads them from the environment. The app's Terraform module
sets them in release-candidate and production when the project's Flightdeck
error reporting is on.

| Variable | What it is |
| --- | --- |
| `ROLLBAR_ACCESS_TOKEN` | The server token. Never log it or commit it. |
| `ROLLBAR_ENDPOINT` | Where reports go (Flightdeck). |
| `ENVIRONMENT` | Sent with each report (`staging` or `production`). |
| `GIT_SHA` | The commit the image was built from (the Dockerfile's last lines), sent as the code version. |

Unless the token and the endpoint are both set, `errreport.New` returns
`errreport.Noop`: no client is built, nothing is sent and nothing is warned
about. That is the normal state on your machine, in tests and in CI. The
endpoint is never written in the app (a test fails if any file names it), so
the same image reports to the right place wherever it runs.

## What is reported

- **Web:** every 500 and every panic in a handler. A handler that returns an
  error it did not mean for the person (anything but `web.Error`) gets a 500
  page, and the error is reported. A panic is reported with its stack, and
  the person still gets a 500.
- **Queue:** a job that failed for good (its last attempt failed, or its
  lease ran out on the last attempt), and a panic in a handler at once, with
  the job's kind, id and attempts. An attempt that returns an error and will
  be tried again is not reported.
- **Migrate:** a migration that fails, which also stops the deploy.

A report carries the request's method, path and the headers that cannot hold
a credential. It never carries the body, the query string, a cookie, the
`Authorization` header or the IAP header.

## Using it

- Most code needs nothing: return the error, and the web layer or the queue
  reports it.
- Code that handles an error and still wants it seen takes an
  `errreport.Reporter` and calls `Error(ctx, err)`. Attach the request or the
  job with `errreport.WithRequest` or `errreport.WithJob`.
- Each role builds one reporter when it starts and calls `Close` before it
  returns (`cmd/server/run.go`). `Close` sends what is still queued, waiting
  at most 2 seconds; each send has a 5 second limit.
- In tests, `internal/errreport/errreporttest` has a `Recorder` that keeps
  what it was given. See `internal/web/errreport_test.go` and
  `internal/queue/errreport_test.go`.

Never build your own error reporter, and never import the SDK outside
`internal/errreport`.

## In a port

It stays wired in, as sign-in does: it is part of running on the platform. If
the owner wants no error reports, the Terraform leaves the app's Flightdeck
error reporting off, and nothing in the app changes.
