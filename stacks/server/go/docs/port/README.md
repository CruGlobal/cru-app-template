# The port

This repo is a port of an existing app (`.cru-mode` says `port`). This folder
holds what the port needs and a new app does not.

**The old app:** `<owner/repo>` at commit `<sha>`. Fill this in once. Agents
read the old app's code and tests at that commit to learn what to build, and
never change its repo. Move the commit forward on purpose, in its own pull
request, and say why in `decisions.md`.

| File | What it holds |
| --- | --- |
| `work-plan.md` | The order of the work: one small slice at a time. |
| `decisions.md` | Choices made for the port, with the date and who made them. |
| `differences.md` | Every deliberate difference from the old app, one line each. |
| `finishing.md` | How this repo becomes a normal app once the port is done. |

The rules are in `AGENTS.md` ("Port rules"). The short form: port the old code
and its tests, make them pass, and keep unfinished work on its branch. There
are no feature flags in a port.
