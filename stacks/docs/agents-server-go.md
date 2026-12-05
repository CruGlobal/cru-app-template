
`make check` is the one gate: CI runs it and nothing else (`make db-up` first
starts the local Postgres its tests need). It runs every step even after one
fails, keeps each step's log in `tmp/check/`, and ends with the line
`make check: all steps passed (<duration>)`. Keep new packages under
`internal/` and new programs under `cmd/<name>/`.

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
  `make check-slice` (every step on the whole tree, but the tests only of the
  packages you changed) and waits for it with a heartbeat line every 30
  seconds. Never end a turn while your own check runs; if it stops at its
  time limit, run it again and it picks the same run up. One check at a time
  per worktree.
- **Read the gate's last line**, not an exit code:
  `make check-slice: all steps passed (<duration>; tests of <n> of <m> packages)`.
  The commit hook lets through only the tree the check passed on.
- **`bin/train <branch>...`** lands ready branches as one ordinary pull
  request: it merges them one by one, runs the full `make check`, bounces a
  branch that breaks it, and never pushes to main. A break in a package your
  slice did not test is yours to fix when the train bounces your branch.
- **Stay in your area** (`ownership.txt`, `bin/check-ownership <area>`), and
  write one new handoff note per task, `docs/notes/<area>/<date>-<topic>.md`.
- **Never `pkill -f`, `killall` or kill by pattern**: other agents and the
  train run the same command lines. Never touch a database outside your own
  test prefix. Never weaken a test or a gate step to get green.
