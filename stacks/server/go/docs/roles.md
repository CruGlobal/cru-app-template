# The three roles

The app is one binary, `/server`, in one image. The first argument picks the
role. The code is in `cmd/server/run.go`.

| Role | Command | What it does |
| --- | --- | --- |
| serve | `/server` (or `/server serve`) | The web app on `$PORT`. This is the image's `CMD`. |
| worker | `/server worker` | Runs the job queue (`docs/queue.md`). It also answers `GET /up` on `$PORT`. |
| migrate | `/server migrate` | Applies the migrations, then exits. |

On your machine: `bin/task run`, `bin/task worker` and `bin/task migrate` (see
`docs/first-hour.md`).

Every setting comes from the environment at run time, so the same image runs
in every place. The roles differ only in the command that Terraform gives
them. Migrations run only in the migrate role. `serve` never migrates when it
starts, and the image has no `ENTRYPOINT` that could.

## Health: `/up`

`GET /up` answers `200` with `{"status":"ok"}`. It needs no sign-in. It
answers from the process alone and never touches the database, so a slow or
busy database never makes the platform restart a healthy app. The worker
answers `/up` the same way. There is no readiness route. If one is ever
wanted, make it a separate route and leave `/up` as it is.

`serve` and `worker` still check the database once when they start (a ping),
so a wrong database setting stops the start instead of the first request.

## On Cloud Run

Ask for these in the app's Terraform (the gcp/cloudrun/app module, through
TerraBloks; see QUICK_START.md):

- **The web service**: the `app` service, with `healthcheck_path = "/up"`.
  The module's default path is a Rails one.
- **The worker**: a second entry in `services`, with `type = "worker"`,
  `command = ["/server", "worker"]` and `min_capacity = 1`. A service that is
  not of type `app` keeps its CPU when idle, which a worker needs. With no
  instance running, queued jobs wait forever, because nothing sends the
  worker a request to wake it.
- **The migrate job**: `database_migrations = { enabled = true, command =
  ["/server", "migrate"] }`. That makes the `db-migrate` Cloud Run job. The
  deploy runs it to the end with the new image before it updates any
  service, and a failed run stops the deploy and leaves the running services
  as they were. The module's default command is the Rails one, so a Go app
  must set it.

Cloud Run stops a container 10 seconds after `SIGTERM`. `serve` gives open
requests 8 seconds; the worker gives running jobs 8 seconds and puts back a
job that is still going.

## On ECS

The same image and the same three commands, set in the aws/ecs/app module:

- **The web service**: the `app` service. Set the target group's health
  check path to `/up` (the module's default is a Rails one).
- **The worker**: one more entry in `services` with `type = "daemon"`, which
  makes a service with no load balancer, and the command
  `["/server", "worker"]` (the module takes it JSON encoded).
- **The migrate job**: `database_migrations` with
  `command = ["/server", "migrate"]`. The module's default command is the
  Rails one, so a Go app must set it.

The module's other defaults (an nginx sidecar, for one) are for Rails apps.
Read the module's README when you write the Terraform. Nobody has run this
image's worker or migrate role on ECS yet: test them on stage once.

An ECS app has no sign-in. See the warning in AGENTS.md.

## Adding a role

A new long-running role is a new `case` in `run` (`cmd/server/run.go`), a
task in `Taskfile.yml` if people run it by hand, and a boot test in
`cmd/server/boot_test.go`. A job that runs on a schedule is a scheduled job in
the Terraform with its own command, not a loop inside the worker.
