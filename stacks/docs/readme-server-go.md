
### What you get

- **One gate.** `bin/task check` runs the generated-code check, golangci-lint,
  nilaway, the tests with the race detector and govulncheck. CI runs only
  `bin/task check`, and the commit hook refuses a commit it did not pass on.
- **A web app on Go's standard library.** Its own HTTP routes, templ pages,
  sqlc queries on Postgres, a sealed cookie session, flash messages, and
  cross-site form protection with no tokens to manage.
- **Three roles from one image:** the web app, a job queue worker, and a
  migrate job (`docs/roles.md`).
- **Error reports to Flightdeck**, wired in and off until the Terraform sets
  them (`docs/errors.md`).
- **Four test families**, each with a working example (`docs/testing.md`).
- **Tooling for several coding agents at once:** worktrees, a fast per-branch
  check, and a local train that lands many branches as one pull request
  (`docs/agents/README.md`).

The example app is a task list with one status change, which queues one
background job. It is there so every test has something real to test.
Replace it as the real app arrives.

New here? `docs/first-hour.md` goes from a fresh copy to a green commit.
