
`bin/task check` is the one gate: CI runs it and nothing else (`bin/task db-up`
first starts the local Postgres its tests need). It runs every step even after
one fails, keeps each step's log in `tmp/check/`, and ends with the line
`bin/task check: all steps passed (<duration>)`. Keep new packages under
`internal/` and new programs under `cmd/<name>/`.

New here? `docs/first-hour.md` goes from a fresh copy to a green commit, step
by step.

### Commands

Only Go and Docker need installing. The commands are tasks in `Taskfile.yml`,
and `bin/task` runs them with the version of [Task](https://taskfile.dev) it
pins (`bin/task --list` names them all). Every other tool is pinned in `go.mod`
(templ) or `tools/go.mod` (sqlc, golangci-lint, nilaway, govulncheck) and runs
through `go tool`.

| Command | What it does |
| --- | --- |
| `bin/task db-up` | Starts the local Postgres in Docker, on port 54329. `bin/task db-down` stops it. |
| `bin/task migrate` | Applies the migrations to the local database. The server never migrates by itself. |
| `bin/task run` | The web app on <http://localhost:8080>, on the local database. |
| `bin/task worker` | The job queue worker, next to `bin/task run`. |
| `bin/task generate` | Regenerates the templ views and the sqlc queries. Run it after you change a `.templ` file, a query or a migration, and commit what it writes. |
| `bin/task check-slice` | The gate for a commit on your own branch (see below). `scripts/wait-check` runs it for you. |
| `bin/task check` | The full gate, as CI runs it. |
| `bin/task build`, `bin/task image` | The binary as `./server`, and the container image the way the pipeline builds it. |

### What is where

```
cmd/server/              the one binary: serve (the default), worker, migrate (run.go)
api/openapi.yaml         the contract for the JSON routes, served at /openapi.yaml
internal/config          every setting, read from the environment in one place
internal/db              the database helper and the migration runner
internal/db/migrations   SQL migrations, NNNN_what.sql, run in name order
internal/db/queries      SQL for sqlc  ->  internal/db/sqlcdb (generated)
internal/model           domain types and typed status values
internal/tasks           the example area: a task list with one status change
internal/queue           the Postgres job queue (docs/queue.md)
internal/notify          the example outside system: interface, stand-in client, fake
internal/errreport       error reports to Flightdeck (docs/errors.md)
internal/signin          the IAP sign-in check (Cloud Run only, docs/sign-in.md)
internal/flags           the feature-flag client (a new app only)
internal/web             routes, the sign-in seam, handlers, session, forms
internal/web/views       templ components
internal/web/webtest     the test harness: the real app and a browser-like client
internal/testkit         a fresh database per test, and Race for two-at-once tests
internal/opstest         tests that pin the gate, CI, the Dockerfile and the tooling
docs/                    how each part works (below); docs/port/ in a port only
```

The example app (tasks, the notifier) is there so every test family has
something real to test. Replace it as the real app arrives.

### Rules for code

- **Typed everything.** templ for HTML, sqlc for SQL (never a query string
  built by hand), typed status values with switches that name every value.
  Generated code (`*_templ.go`, `internal/db/sqlcdb`) is committed and
  changed only by `bin/task generate`.
- **Only `internal/config` reads settings.** Every setting comes from the
  environment at run time; never bake one into the image.
- **Handlers return `(web.Response, error)`.** Return `web.Error(status,
  message)` for an answer a person may read. Any other error is a 500 that
  shows no detail and is sent to Flightdeck.
- **Routes live in `internal/web/routes.go`.** Every route needs sign-in
  unless its row says `Public: true`, and only `/up` does. Never mark a route
  public to make a test pass; tests sign in through the harness. A new
  public route is the owner's decision.
- **Background work goes through `internal/queue`.** Enqueue in the same
  transaction as the change that needs the job, and make a handler safe to
  run twice (`docs/queue.md`).
- **Every outside system is an interface plus a fake.** No test reaches a
  real one (`internal/notify` is the pattern).
- **Every status change gets a two-at-once test**, and a new page or API
  route joins its test family (`docs/testing.md`).
- **No new module without the owner's OK.** Never use `//nolint` without the
  linter's name and a reason.
- **Writing style:** plain words, short sentences, no em dashes.

### Docs

- `docs/first-hour.md`: from a fresh copy to a green commit.
- `docs/roles.md`: the three roles, `/up`, and the Terraform each runtime
  needs.
- `docs/database.md`: the local Postgres, migrations, queries, test databases.
- `docs/queue.md`: the job queue.
- `docs/testing.md`: the test families, the web test harness, fakes.
- `docs/errors.md`: error reports to Flightdeck.
- `docs/sign-in.md`: sign-in behind IAP (Cloud Run only).
- `docs/agents/`: how agents work here, and the brief templates.
- `docs/notes/`: one handoff note per task.
- `docs/port/` (a port only): the old app, the work plan, decisions,
  differences from the old app, and how to finish the port.

### How agents work here

This app is set up for coding agents, several at once. `docs/agents/` holds
the full rules and the brief templates (`brief-common.md`, `brief-task.md`,
`brief-risk.md`).

- **One small task per agent**, about one commit, on its own branch in its
  own worktree: `bin/worktree <name> [<area>]` gives it its own dev port,
  test databases and temp folder in a git-ignored `.env.development`. Then
  it reports `ready <branch> <sha>` with the gate's last line and stops. The
  next task goes to a fresh agent.
- **Before a commit on your branch, run `scripts/wait-check`.** It starts
  `bin/task check-slice` (every step on the whole tree, but the tests only of the
  packages you changed) and waits for it with a heartbeat line every 30
  seconds. Never end a turn while your own check runs; if it stops at its
  time limit, run it again and it picks the same run up. One check at a time
  per worktree.
- **Read the gate's last line**, not an exit code:
  `bin/task check-slice: all steps passed (<duration>; tests of <n> of <m> packages)`.
  The commit hook lets through only the tree the check passed on.
- **`bin/train <branch>...`** lands ready branches as one ordinary pull
  request: it merges them one by one, runs the one full `bin/task check` on the
  merged tree, bounces a branch that breaks it, and never pushes to main. A
  break in a package your slice did not test is yours to fix when the train
  bounces your branch.
- **Stay in your area** (`ownership.txt`, `bin/check-ownership <area>`), and
  write one new handoff note per task, `docs/notes/<area>/<date>-<topic>.md`.
- **Never `pkill -f`, `killall` or kill by pattern**: other agents and the
  train run the same command lines. Never touch a database outside your own
  test prefix. Never weaken a test or a gate step to get green.
