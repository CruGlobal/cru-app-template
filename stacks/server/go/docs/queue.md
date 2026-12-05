# The job queue

`internal/queue` is a small job queue kept in Postgres: one table, `jobs`, in
the app's own database (migration `internal/db/migrations/0002_jobs.sql`).
There is nothing else to run or pay for. The worker role runs it
(`docs/roles.md`).

## Use it

```go
// 1. A kind and its payload, next to the code that enqueues it.
const KindTaskCompleted queue.Kind = "task_completed"

type TaskCompleted struct {
	TaskID int64  `json:"task_id"`
	Title  string `json:"title"`
}

// 2. Enqueue. With the pool, the job is saved at once. With the caller's
//    transaction, it is saved only if that transaction commits.
_, err := queue.Enqueue(ctx, tx, KindTaskCompleted, TaskCompleted{TaskID: id, Title: title})

// 3. A handler. The package that owns the kind registers it, and the worker
//    role calls Register (see worker in cmd/server/run.go).
func (s *Service) Register(w *queue.Worker) {
	w.Handle(KindTaskCompleted, queue.Typed(s.notifyCompleted))
}
```

`tasks.Complete` (`internal/tasks/tasks.go`) is the worked example. The status
change and the job that tells the outside world about it are one transaction:
either the task is done and the job exists, or neither happened. The handler
calls the outside system later, with retries, so an outside system that is
down neither fails nor undoes the change.

Options: `queue.After(d)` makes a job wait, and `queue.MaxAttempts(n)` changes
how many times it is tried (5 by default).

A new package with jobs adds one line to `worker` in `cmd/server/run.go`: its
`Register(w)`.

## Run it

```sh
make worker      # on your machine, next to make run (it answers /up on 8081)
/server worker   # in the image: a second service, see docs/roles.md
```

## How it behaves

- **One job, one worker.** A worker takes a job with
  `FOR UPDATE SKIP LOCKED`, so many workers can ask at once and each job goes
  to exactly one of them. Each worker runs 2 jobs at a time by default.
- **Retries, with a longer wait each time.** A handler that returns an error,
  or panics, is tried again after 15s, 30s, 1m, 2m and so on, up to one hour
  between tries. After the last attempt the job is marked `failed` and kept,
  with the error in `last_error`, for a person to look at. A job that fails
  for good is sent to Flightdeck (`docs/errors.md`).
- **A lease, not a held lock.** One attempt may run for 5 minutes (the lease).
  The handler's context ends then. If the worker dies, another worker takes
  the job once the lease has run out, and the dead worker's late answer is
  ignored.
- **So a handler can run twice** for one job: a crash after the work but
  before the answer, or a handler that ignores its context past the lease.
  Write handlers so that doing the work twice is harmless.
- **Graceful shutdown.** On `SIGTERM` the worker takes no new job and gives
  the running ones 8 seconds (Cloud Run stops a container after 10). A job
  still running then is put back in the queue, and that attempt does not
  count.
- **Unknown kinds wait.** A worker takes only the kinds it has a handler for,
  so during a deploy an old worker leaves a new kind for the new worker.

## What it leaves out

It is small on purpose. It has no:

- recurring or scheduled jobs (use a scheduled job in the Terraform, with its
  own command);
- priorities or named queues;
- limit on how many jobs of one kind run at once, and no unique jobs;
- `LISTEN` and `NOTIFY` (an idle worker looks once a second instead);
- clean-up of `done` and `failed` rows (they stay until you delete them);
- screen to look at jobs, and no way to retry a failed job but SQL;
- batches, job chains or progress.

If the app needs several of these, look at River (`github.com/riverqueue/river`) before
growing this package. Adding a module is a decision for the owner.

## Tests

- `internal/queue/queue_test.go`, on a real database: the two-at-once test
  (`TestTwoWorkersOneJob`: eight workers ask for one job at the same moment,
  and exactly one runs it), many workers on many jobs, retries and their
  waits, giving up, enqueue in a transaction, a lease that runs out,
  shutdown, panics and unknown kinds.
- `internal/queue/errreport_test.go`: what is sent to Flightdeck.
- `internal/tasks/tasks_test.go`: the job is queued with the status change,
  and rolls back with it.
- `cmd/server/boot_test.go` (`TestBootWorker`): the real binary runs
  `server worker` and finishes a job that `tasks.Complete` queued.
- In a web test, `h.RunJobs()` runs every ready job, as the worker would, so a
  test can check what a job did (`internal/web/webtest`).
