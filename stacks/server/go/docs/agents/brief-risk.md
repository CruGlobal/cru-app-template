# Risk task: <short title>

Worktree: `<worktree>` (branch `<branch>`, area `<area>`). Follow
`docs/agents/brief-common.md`.

This task is on the risk list: money totals, status changes that cannot be
undone, writes to another system, or sign-in. A mistake here is costly, so
it gets more proof and a deeper review.

Goal: <what must be true when this lands>.

Proof owed, beyond the common rules:
- Expected values come from the source of truth (the old app, a spec, the
  owner), never from this code's own output.
- A two-at-once test for every status change: two requests race, and exactly
  one wins.
- A test for each way it must refuse (bad input, wrong person, wrong state).
- Run the full `bin/task check` once (`scripts/wait-check check`) before you
  report, and paste its last line too.

Files you own for this task: <paths>. Anything else: stop and ask.

Report the risks you see that the tests do not cover. A second agent reviews
this slice in depth before it lands.
