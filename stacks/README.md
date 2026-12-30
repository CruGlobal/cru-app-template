# Starter stacks

`bin/use-stack <type> <language>` copies one of these to the repo root and
deletes the rest. Two axes:

| Axis         | Values                           |
| ------------ | -------------------------------- |
| **type**     | `ecs`, `cloudrun`, `lambda`      |
| **language** | `go`, `nodejs`, `ruby`, `python` |

Lambda has two of the four: `go` and `nodejs`. Ruby starts too slowly for a
function that cold-starts on demand, and Python is not offered on Lambda for
now. `bin/use-stack lambda ruby` and `lambda python` refuse and suggest `go` or
`nodejs`. Both languages stay on ECS and Cloud Run.

## Why there is no `stacks/ecs/` or `stacks/cloudrun/`

There are two *shapes* of app here, not three:

- **A server** that listens on `$PORT` and answers a health check. This is what
  both **ECS** and **Cloud Run** run, and the scaffold is byte-for-byte the
  same — the platform difference (an ALB target group vs. Cloud Run's own
  router) is entirely on the infrastructure side, not in the app. So both types
  share `stacks/server/<language>/`, and `bin/use-stack` maps `ecs` and
  `cloudrun` onto it.
- **A handler** invoked by an event, with no port and no health URL. That's
  **Lambda**: `stacks/lambda/<language>/`. It needs its own scaffold because
  the base image, the entry point, and Cru's Lambda wiring (the
  secrets-lambda-extension, the DataDog lambda-extension) are all
  different.

The three predecessor templates (`cru-app-ecs-template`,
`cru-app-cloudrun-template`, `cru-app-lambda-template`) proved this: the ECS and
Cloud Run stacks differed only in code comments and one Flask patch version.
Duplicating them here would have been two copies to keep in sync for no
behavioural difference.

The **type** still matters, and it is a real input — `bin/use-stack` writes it
into `.github/workflows/pipeline-v2.yml` as the `type:` passed to
`build-candidate.yml`, which selects the build recipe (ECR vs. Artifact
Registry, the Lambda-specific `--provenance=false`, and so on). Everything
*after* the build — deploy, promote, rollback — resolves the type server-side
from the app's `CruApplicationInfo` record, which is why those workflows are
type-agnostic and this repo ships one pipeline for all three types.

## The Go Lambda image

The Node Lambda stack runs on a managed runtime. Its image sets
`AWS_LAMBDA_EXEC_WRAPPER` to the secrets-lambda-extension's `secrets-wrapper`,
and the runtime starts it before the function. A Go binary needs no runtime and
no OS, so `stacks/lambda/go/` runs on `distroless/static`, the same base as the
Go server stack. There are no OS packages with code in them to patch or for a
scanner to flag, and no shell. `secrets-wrapper` is a bash script, so the image
uses the extension's `secrets exec` instead:

```dockerfile
ENTRYPOINT ["/opt/secrets-lambda-extension/bin/secrets", "exec", "--", "/var/task/bootstrap"]
CMD ["bootstrap"]
```

`secrets exec` reads the app's SSM parameters into the environment, the same ones
the Node stack gets, then becomes the Go binary. If it can't read them, it exits
and the function fails to start, as in the Node stack. If the image is changed so
it never runs, the function starts without its secrets; the errors example
(`stacks/docs/errors-lambda-go.md`) logs an error at start when
`ROLLBAR_ENDPOINT` is set but `ROLLBAR_ACCESS_TOKEN` is not, which is how that
shows up.

The `aws/lambda/app` Terraform module sets its own command on the function, which
replaces `CMD`. Either way it reaches the Go binary as an argument, and the
binary ignores it.

What else is different from the Node stack:

- **The secrets binary is built from source**, from the `tool` line in `go.mod`,
  so it gets the app's Go version and AWS SDK. To move it:
  `go get -tool github.com/CruGlobal/secrets-lambda-extension@<version>`. A
  release that needs a newer Go means moving both Go stacks to that version.
- **The Datadog extension is the `-alpine` build**, which is static. The plain
  one is linked to glibc and can't start on this base.
- **The image writes `/etc/hosts` and an empty `/etc/resolv.conf`.** Lambda
  mounts its own copies over them, but only if they are there, and the base has
  neither. Without them `localhost` goes to DNS, and in a VPC the function can
  hang at start until it times out. Docker adds both to a running container, so a
  local run can't catch it.
- **The base and the Datadog extension are pinned by digest.** An app's Dependabot
  opens a PR for each update, and merging it is what gets the update built.
- **There is no Lambda emulator in the image**, so a local run mounts one. It also
  hides `/opt/extensions`, because under the emulator the Datadog extension never
  finishes an invocation. The README of an activated app shows the commands.

## What every stack contains

- `Dockerfile` — ends with the `ARG GIT_SHA` / `ENV GIT_SHA` pair (the commit,
  which error reports send as their code version) and then the fleet's
  `ARG VERSION="dev"` / `ENV DD_VERSION=${VERSION}` pair, which
  `build-candidate` fills with the build identity. Nothing environment-specific is ever baked in: pipeline v2 is
  build-once, and the same bytes run on release-candidate and production.
- `build.sh` — what CI runs. It forwards `$DOCKER_ARGS` (tags, `--push`,
  `--build-arg VERSION`) and adds the language version read from
  `.tool-versions`.
- `.tool-versions` — the pinned language version (asdf / mise).
- A dependency manifest, and a minimal app that already builds and works.

The Go stacks also ship `.golangci.yml` and pin `golangci-lint` in
`.tool-versions`, because their CI lints. Keep the two Go stacks on the same Go
and golangci-lint versions. Their `go.mod` names the module
`__CRU_GO_MODULE__`, which `bin/use-stack` replaces with the repository's path
(`github.com/<owner>/<repo>`, from the `origin` remote or else the directory
name).

## The database helper (server stacks only)

Each `stacks/server/<language>/` also ships a small Cloud SQL connection helper
(`src/db.ts`, `app/db.py`, `lib/db.rb` or `internal/db/db.go`). ECS and Cloud Run
share it. It does
nothing until the app calls it, and it uses IAM login only when the `DATABASE_*`
variables are set, so an ECS app is unaffected. Lambda stacks have none.

Its docs live in `stacks/docs/database-<language>.md`. `bin/use-stack` copies the
one for the chosen language into the `CRU:DATABASE` blocks of README.md,
AGENTS.md and QUICK_START.md. Change the helper and its fragment together.

## The IAP sign-in gate (server stacks only)

Each server stack checks Google IAP's signed assertion with
[`cru-iap`](https://github.com/CruGlobal/cru-iap) (`src/app.ts`, `app/main.py`,
`lib/app.rb` or `cmd/server/iap.go`). Every route but `/up` needs a verified
assertion, else 401 with an `iap_rejected` log line. It fails closed in every
environment, even with `IAP_AUDIENCE` unset. `/up` stays open because it is the
health check, and the probe calls the container directly, not through IAP.

The gate is for Cloud Run only. ECS has no IAP in front, so there it would 401
everything, and cru-iap would keep the dev bypass on (it turns that off only
when it sees `IAP_AUDIENCE` or Cloud Run). So `bin/use-stack` strips it for ECS:
lines between `// CRU:IAP` and `// /CRU:IAP` (or `#`) are the gate, and a
`// CRU:ECS ` line is its ECS replacement, commented out. Cloud Run keeps the
gate and drops the ECS lines; ECS does the opposite, and also loses `cru-iap`
from its manifest, `cmd/server/iap.go` and `.env.development.example`. Keep
the markers whole-line, and keep both versions building: CI activates every
combo and runs its tests.

Locally, `CRU_IAP_DEV_BYPASS_EMAIL` supplies the identity. Each stack ships
`.env.development.example` with a `replace-me@cru.org` placeholder. Each dev
copies it to `.env.development` (gitignored) and sets their own email; without
that file, local requests get a 401. Only the local run command reads it
(`npm run dev`, `python -m app.main`, puma outside production, `go run`), and
`.dockerignore` keeps it out of the image.
cru-iap also refuses the bypass when `IAP_AUDIENCE` is set or on Cloud Run.
Ruby also strips `X-Forwarded-Host`, which Rack would otherwise trust for the
host.

`bin/use-stack` fills the `CRU:IAP` blocks of README.md, AGENTS.md and
QUICK_START.md for Cloud Run and empties them for ECS and Lambda, which have no
gate.

## Error reporting examples

Every stack, server and Lambda, has an example of reporting errors to Flightdeck
through the Rollbar SDK, in `stacks/docs/errors-<server|lambda>-<language>.md`.
`bin/use-stack` copies the one for the chosen stack into the `CRU:ERRORS` block
of AGENTS.md. They are docs, not code the stack runs, because where an app hooks
in its error reporting depends on the framework it grows into. Each example was
run against a fake Rollbar endpoint before it went in: keep it that way when you
change one, because a broken example here is copied into every new app.

## Feature flag examples

Every stack also has an example of setting up its feature-flag client, in
`stacks/docs/flags-<server|lambda>-<language>.md`. `bin/use-stack` copies the
one for the chosen stack into the `CRU:FLAGS` block of AGENTS.md. Like the
error-reporting examples they are docs, not code the stack runs. The server
ones wait for the first fetch before serving; the Lambda ones refresh from the
handler, because Lambda freezes the function between invocations and a
background timer would not run. Each example was run against a local flag
document before it went in: keep it that way.
