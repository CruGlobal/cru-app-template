# Task: <short title>

Worktree: `<worktree>` (branch `<branch>`, area `<area>`). Follow
`docs/agents/brief-common.md`.

Goal, in one or two sentences: <what the app should do when this lands>.

How to build it:
- A new app builds it behind a feature flag, off by default, with a test for
  each side of the flag.
- A port reads the old app's code and its tests for this feature at the
  pinned commit, ports both, and makes them pass. Unfinished work stays on
  its branch; there are no flags.

Files you own for this task: <paths>. If the job needs another file, stop
and say so in your report.

Tests to add or port: <which>, next to the code they test.

Done when: the tests pass, `scripts/wait-check` ends with
`bin/task check-slice: all steps passed (...)`, and the handoff note is written.
