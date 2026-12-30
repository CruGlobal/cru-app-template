# The database

The app keeps its data in Postgres. How it connects in the cloud (IAM sign-in
on Cloud SQL, or a password) is in README.md, "Database (Cloud SQL)". This file
is about working with the database day to day.

## The local Postgres

`bin/task db-up` starts Postgres 17 in Docker (`docker-compose.yml`) on
`localhost:54329`, with the user, password and database all `app`.
`bin/task db-down` stops it. `Taskfile.yml` points `bin/task run`,
`bin/task worker`, `bin/task migrate` and the tests at it. These are local
settings only.

Two apps on one machine need two ports: set `DB_PORT` in your
`.env.development`.

## Migrations

- One SQL file per change in `internal/db/migrations`, named
  `NNNN_what.sql` (for example `0003_add_owner.sql`). They run in name order.
- `server migrate` (`bin/task migrate` on your machine) applies the ones that have
  not run yet, each in its own transaction, and records them in
  `schema_migrations`. Running it again does nothing. Two runs at once take
  turns (an advisory lock).
- The files are built into the binary, so the image needs nothing else.
- Migrations run only in the migrate role: on your machine by hand, and in
  the cloud as the deploy's migrate job, before any service gets the new
  image (`docs/roles.md`). The web server never migrates.
- Never edit a migration that has run anywhere but your machine. Add a new
  one. A deploy runs the new image's migrations while the old image still
  serves, so a change that drops or renames something the old code uses takes
  two deploys: first stop using it, then remove it.

## Queries

Every query is SQL in `internal/db/queries/*.sql`. sqlc turns them into typed
Go in `internal/db/sqlcdb`, checked against the migrations. Never build a
query string by hand.

After you change a query or a migration, run `bin/task generate` and commit the
generated files with it. `bin/task check` fails when the generated code is stale.
Never edit `internal/db/sqlcdb` by hand.

Status columns map to typed values in `internal/model` (see `sqlc.yaml`), so
a `switch` over a status must name every value (the linter checks).

## Transactions

A change that must land together goes in one transaction. `tasks.Complete`
(`internal/tasks/tasks.go`) is the example: it changes the task's status and
queues its job (`docs/queue.md`) in one transaction, so both happen or
neither does. A status change also needs a two-at-once test
(`docs/testing.md`).

## Test databases

Tests never share a database. `internal/testkit` gives each test its own
fresh, migrated database (`testkit.NewDB(t)`) and drops it at the end.

- It needs `TEST_DATABASE_URL`, a server where the user may create
  databases. `Taskfile.yml` sets it to the local Postgres; CI sets its own.
- Without it a database test skips, unless `CI` is set: then it fails, so CI
  never skips the database tests without saying so.
- Every database it makes starts with `app_test_` (`DefaultPrefix` in
  `internal/testkit/db.go`). Give the app its own prefix when two apps share a
  Postgres. `bin/worktree` gives each worktree its own (`TEST_DB_PREFIX` in its
  `.env.development`).
- Never touch a database outside your own prefix.
