`internal/db/db.go` connects to Cloud SQL Postgres. `db.Open(ctx, cfg.Database)`
returns a [`pgx`](https://github.com/jackc/pgx) connection pool, where `cfg`
is the app's settings from `config.Load` (`internal/config`, the one place that
reads the environment).

The app already does this: the `serve` and `worker` roles open one pool when
they start, ping it once so a wrong setting stops the start, share it, and
close it on shutdown (`cmd/server/run.go`). A pool is safe to use from many
goroutines at once.

```go
// Import them as "<module>/internal/config" and "<module>/internal/db",
// where <module> is the path after `module` in go.mod.
cfg, err := config.Load(os.Getenv)
if err != nil {
	return err
}
pool, err := db.Open(ctx, cfg.Database)
if err != nil {
	return err
}
defer pool.Close()
```

Queries are not written by hand: they are SQL in `internal/db/queries`, which
sqlc turns into typed Go in `internal/db/sqlcdb` (`bin/task generate`).
`docs/database.md` has the local Postgres, migrations, queries and test
databases.

New apps on the shared Cloud SQL setup log in with **IAM** on Cloud Run. The
Cloud Run service account is the database user, so there is no password to
store. The platform sets these variables for you:

| Variable        | Meaning                                                 |
| --------------- | ------------------------------------------------------- |
| `DATABASE_HOST` | Address of the instance                                 |
| `DATABASE_NAME` | Database to open                                        |
| `DATABASE_USER` | Database user, exactly as Terraform created it          |
| `PGSSLMODE`     | TLS setting for password mode. IAM mode always encrypts |

The helper picks a mode from those variables:

- **IAM mode** (the default on Cloud Run): `DATABASE_HOST`, `DATABASE_NAME` and
  `DATABASE_USER` are set. The helper connects straight to the private IP on
  port 5432. It gets a Google login token (scope `sqlservice.login`) from the
  default credentials and uses it as the password. The token is cached and
  renewed before it expires, and each new connection asks for it, so a
  connection opened after a long idle gap still works. The connection is
  encrypted but the server certificate is not checked, because a per-instance CA
  signs it.
- **Password mode** (works anywhere, including ECS): `DATABASE_URL` or
  `DATABASE_PASSWORD` is set. The helper uses it and does no IAM work. With
  `DATABASE_PASSWORD`, the host, database and user come from `DATABASE_HOST`,
  `DATABASE_NAME` and `DATABASE_USER`. This is also how the app reaches the
  local Postgres: `Taskfile.yml` sets `DATABASE_URL` for `bin/task run`,
  `bin/task worker` and `bin/task migrate`. pgx reads `sslmode` from the URL,
  or from `PGSSLMODE`, the way `psql` does: `require` encrypts without checking the
  server certificate, `verify-ca` and `verify-full` check it, `disable` turns
  TLS off, and nothing at all means `prefer`, which tries TLS and falls back to
  a plain connection.
- **Off**: neither is set. `config.Load` returns an error that names the
  missing variables, so no role starts.

**Migrations.** SQL files in `internal/db/migrations`, applied by the app's own
`server migrate` role (`bin/task migrate` on your machine). In the cloud they run
as the deploy's migrations job: turn on `database_migrations` in the Terraform
with `command = ["/server", "migrate"]`. The job uses the same variables and
the same helper. The module's default command is the Rails one, so a Go app
must set it. Keep `CMD`, not `ENTRYPOINT`, in the Dockerfile: on ECS the job's
`command` replaces only `CMD`, so with an `ENTRYPOINT` the job would start a
second web server instead of migrating. `docs/roles.md` has the three roles.

Do not put a database password in the repo. If you must use password mode, get
the value from the platform's secrets (see QUICK_START.md).
