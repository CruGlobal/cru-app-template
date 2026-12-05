# How agents work here

This app is built mostly by coding agents, often several at once on one
machine. These rules keep them out of each other's way. The brief templates
next to this file carry the same rules into every task.

## One small task per agent

- One agent, one small task, about one commit. Then it reports
  `ready <branch> <sha>` with the gate's last line, and stops for good.
- The next task goes to a fresh agent. It reads its brief and the newest
  handoff note of its area (`docs/notes/<area>/`), not a long history.
- Briefs are short: start from `brief-common.md` plus `brief-task.md`, or
  `brief-risk.md` for work where a mistake is costly.

## Worktrees, gates and the train

- `bin/worktree <name> [<area>]` makes the task's worktree on its own branch,
  with its own dev port, test databases, temp folder and area in a
  git-ignored `.env.development`. Work only there, with absolute paths: the
  shell's working folder does not carry from one command to the next.
- Before each commit on a branch, run `scripts/wait-check` (it runs `make
  check-slice` and waits for it). `make check-slice` runs every step on the
  whole tree, but the tests only of the packages you changed. The commit
  hook lets through only the tree the check passed on.
- Read the gate's last line, not an exit code. A pass ends with
  `make check-slice: all steps passed (...)` or
  `make check: all steps passed (...)`. Each step's log is in `tmp/check/`.
- One check at a time per worktree. Never end a turn while your own check
  runs: `scripts/wait-check` waits in the foreground with a heartbeat. When
  it stops at its time limit, run it again; it picks the same run up.
- `bin/train <branch>...` merges ready branches one by one, runs the one full
  `make check`, bounces a branch that breaks it, and ends with one ordinary
  pull request. A break in a package your slice did not test is yours to
  fix when the train bounces your branch.
- `bin/check-ownership <area>` lists paths you changed outside your area
  (`ownership.txt`). `make check-slice` runs it for the worktree's area.

## Never

- Never `pkill -f`, `killall` or kill by a name or pattern. Other agents and
  the train run the same command lines. Stop only a process you started, by
  its pid.
- Never touch a database outside your own test prefix, or one you did not
  create.
- Never weaken, skip or delete a test, a lint rule or a gate step to get
  green, and never commit with `--no-verify`.
- Never push to main or merge a pull request yourself.

## This box

Fill these in for the machine the agents run on:

- sudo: (how, or "none")
- the longest a foreground command may run: (for example 10 minutes;
  `scripts/wait-check` stops at `WAIT_CHECK_LIMIT`, default 540 seconds)
- ports in use: (the dev ports `bin/worktree` hands out start at 8101)
- slots: `CHECK_TEST_SLOTS` and `CHECK_LINT_SLOTS` (defaults 4 and 3, slot 0
  kept for the train)
