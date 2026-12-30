# My Cru App

> Replace this with a sentence describing what your app does.

A Cru application on **pipeline v2** — build once, promote the artifact.

## Getting started

This repo starts from [`cru-app-template`](https://github.com/CruGlobal/cru-app-template)
and isn't tied to a stack yet. A stack is two choices:

```bash
bin/use-stack <ecs|cloudrun|lambda> <go|nodejs|ruby|python> [--port]
```

|                | `go`                                              | `nodejs`             | `ruby`                      | `python`       |
| -------------- | ------------------------------------------------- | -------------------- | --------------------------- | -------------- |
| **`ecs`**      | full stack: web app, Postgres, queue (no sign-in) | TypeScript on Node   | Rack (upgradable to Rails)  | Flask          |
| **`cloudrun`** | full stack: web app, Postgres, queue, IAP sign-in | TypeScript on Node   | Rack (upgradable to Rails)  | Flask          |
| **`lambda`**   | Go handler                                        | TypeScript handler   | n/a                         | n/a            |

- **type** — where it runs. `ecs` and `cloudrun` give you a web server that
  listens on `$PORT`; `lambda` gives you a handler invoked by an event, in Go
  or TypeScript.
- **language** — what it's written in. If you have no preference, pick
  **`go`**, Cru's default for new apps. Pick **`nodejs`** (TypeScript) when the
  app has a browser front end, or needs a library that only Node has.
- **`--port`** (Go on ECS or Cloud Run only): this app is a port of an
  existing app, so it uses no feature flags. Without it, Go makes a new app.

On ECS and Cloud Run, `go` is the full Go stack: a web app on Postgres, a job
queue, error reports, one `bin/task check` gate, and tooling for coding agents.
On Cloud Run it has sign-in with Google IAP. **On ECS it has no sign-in**: its
example pages, forms and API are open to anyone who can reach the app, so add a
sign-in before it holds real data.

Run it once, review, and commit. It copies your stack to the repo root, wires up
CI and dependency updates, and removes everything it no longer needs — including
itself.

<!-- CRU:STACK -->
**No stack is activated yet.** Run `bin/use-stack` above; this section then
describes the stack you chose, and how to install and run it.
<!-- /CRU:STACK -->

## Database (Cloud SQL)

<!-- CRU:DATABASE -->
**No stack is activated yet.** After `bin/use-stack`, this section describes the
database helper that ships with the `ecs` and `cloudrun` stacks in your language,
including how it logs in to Cloud SQL and which variables it reads.
<!-- /CRU:DATABASE -->

<!-- CRU:IAP -->
## Sign-in (Google IAP)

**No stack is activated yet.** After `bin/use-stack`, the `cloudrun` stacks
fill this section in: their sign-in gate, how to run them locally as yourself,
and how to sign out. ECS and Lambda apps have no IAP in front and no gate, and
the section goes away.
<!-- /CRU:IAP -->

## Deploying

Merging to `main` does not deploy. A nightly build produces a candidate image
that auto-deploys to **release-candidate**; you **promote** that exact artifact
to production from [`cru-deploy`](https://github.com/CruGlobal/cru-deploy). See
**[QUICK_START.md](./QUICK_START.md)** for provisioning (TerraBloks), the Cru
CLI, and the full flow.

## For coding agents

See **[AGENTS.md](./AGENTS.md)** — it explains how this repo is wired and how to
work in it safely.
