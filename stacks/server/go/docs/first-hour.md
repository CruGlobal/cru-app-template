# The first hour

From a fresh copy to a green commit. Run each step from the repo's root, in
order. Each one says what you should see.

## 1. Activate the stack (once)

In a new repo made from the template, pick the runtime and say whether this is
a port of an existing app:

```sh
bin/use-stack cloudrun go            # a new app on Cloud Run (sign-in with IAP)
bin/use-stack cloudrun go --port     # a port of an existing app, on Cloud Run
bin/use-stack ecs go                 # a new app on ECS (no sign-in)
```

It copies this stack to the root, fills in the docs and removes itself. If
`bin/use-stack` is gone, this step is done: `.cru-mode` says `new` or `port`,
and line 3 of AGENTS.md says the same.

Then work on a branch, never on `main`:

```sh
git switch -c use-go-stack
```

## 2. The tools

You need Go and Docker. Nothing else: the other tools are pinned in `go.mod`
and `tools/go.mod` and run through `go tool`. The commands are tasks in
`Taskfile.yml`, run by `bin/task`; `bin/task --list` names them all, and the
first one you run takes a few seconds longer while it builds Task. The Go
version is the one in
`.tool-versions` (`go.mod` says the same). Go 1.21 or newer downloads that
version by itself the first time it needs it.

## 3. Sign in as yourself (Cloud Run only)

On Cloud Run every route but `/up` needs a signed-in person. On your machine
that is you:

```sh
cp .env.development.example .env.development
# then, in .env.development, put your own email in place of replace-me@cru.org
```

Git ignores `.env.development`, and it never reaches the image. Without it,
`bin/task run` stops at once and says `IAP_AUDIENCE is not set`. An ECS app has
no sign-in and skips this step.

## 4. The database

```sh
bin/task db-up       # Postgres 17 in Docker, on localhost:54329
bin/task migrate     # create the tables
```

`bin/task migrate` logs one `migration applied` line per migration, then
`migrate done`. Run it again after you add a migration. The server never
migrates by itself.

If port 54329 is taken (another app's Postgres), set `DB_PORT=<free port>` in
`.env.development` and run both again.

## 5. Run it

```sh
bin/task run
```

Open <http://localhost:8080>: the example task list. On Cloud Run the page
header shows your email. `curl localhost:8080/up` answers
`{"status":"ok"}`. Stop it with Ctrl-C.

The job queue's worker runs next to it, in a second terminal:

```sh
bin/task worker      # it answers /up on localhost:8081
```

Finish a task on the page, and the worker logs the job that tells the
(stand-in) outside system about it.

## 6. Check

Stage everything, then run the gate for a commit on your branch:

```sh
git add -A
scripts/wait-check
```

`scripts/wait-check` runs `bin/task check-slice` in the background and prints a
heartbeat line every 30 seconds until it ends. It runs every step on the
whole tree (generated code, lint, nil checks, the vulnerability scan) but the
tests only of the packages your branch changed. On the first branch, that is
every package. Read its last line, not the exit code. A pass is:

```
bin/task check-slice: all steps passed (<duration>; tests of <n> of <m> packages)
```

A failure names the failed steps; each step's log is in `tmp/check/`. Fix,
`git add -A`, and run it again. If it stops at its time limit, run it again:
it picks up the same run.

`bin/task check` is the full gate, the one CI runs. Run it when you want the same
answer CI will give.

## 7. Commit

Commit exactly what was checked, with the gate's last line in the body:

```sh
git commit -m "chore: use the go stack" -m "bin/task check-slice: all steps passed (...)"
```

The commit hook (installed by the first check) refuses a commit of any tree
the check did not pass on. If it refuses, something changed after the check:
`git add -A` and check again. Never use `--no-verify`.

Then push the branch and open a pull request with a Conventional Commit title
(ask the person you work for before you push). CI runs `bin/task check`, and the
pull request merges when the required checks pass.

## Next

- AGENTS.md: the rules for this repo, and where everything is.
- `docs/roles.md`: what the Terraform needs for the web app, the worker and
  the migrations.
- `docs/agents/README.md`: several agents at once (`bin/worktree`, slots, the
  train).
