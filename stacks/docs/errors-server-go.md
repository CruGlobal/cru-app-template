The Go SDK, [`github.com/rollbar/rollbar-go`](https://github.com/rollbar/rollbar-go),
is already wired in, and the rules above are already kept. There is nothing to
set up.

- `internal/errreport` is the one package that imports the SDK (the linter
  refuses it anywhere else). It reads `ROLLBAR_ACCESS_TOKEN`,
  `ROLLBAR_ENDPOINT`, `ENVIRONMENT` and `GIT_SHA` through `internal/config`.
  Unless the token and the endpoint are both set, it builds no client and
  sends nothing.
- The web layer reports every 500 and every panic. The queue reports a job
  that failed for good, and a panic in a job. `server migrate` reports a
  failed migration.
- Each role (`serve`, `worker`, `migrate` in `cmd/server/run.go`) calls the
  reporter's `Close` before it exits, so what is queued is sent, with a time
  limit on each send.
- To report an error you handle yourself, take an `errreport.Reporter` and
  call `Error(ctx, err)`. Tests use `internal/errreport/errreporttest`.

`docs/errors.md` has the details.
