# Common rules for every task (paste at the top of every brief)

You are one agent with one small task. Do it, report, and stop.

Read first: AGENTS.md, your brief, and the newest note in
`docs/notes/<area>/`. Grep other docs; do not read them through.

- Work only in your worktree, `<worktree>`, on branch `<branch>`. Use
  absolute paths (`git -C <worktree>`, `<worktree>/bin/task`): the shell's
  working folder does not carry over between commands.
- Touch only what your task needs. Stay in your area (`bin/check-ownership`).
- Before your commit, run `<worktree>/scripts/wait-check`. It runs
  `bin/task check-slice` and waits for it with a heartbeat. Never end your turn
  while your own check runs; if it stops at its time limit, run it again.
- Judge the check by its last line, not an exit code. Commit only when it
  ends with `bin/task check-slice: all steps passed (...)`, and paste that line
  into the commit body. At most two check rounds; then report what is red.
- Never `pkill`, `killall` or kill by pattern: other agents and the train
  run the same commands. Stop only a process you started, by its pid.
- Never weaken, skip or delete a test or a gate step. Never `--no-verify`.
  Never push, open a pull request or merge.
- Never touch a database outside your own test prefix.
- Writing style: plain words, short sentences, no em dashes.

End with one new handoff note, `docs/notes/<area>/<yyyy-mm-dd>-<topic>.md`
(see `docs/notes/README.md`), in the same commit. Then report
`ready <branch> <sha>`, the check's last line, anything you could not
verify, and any choice the next task depends on. Then stop.
