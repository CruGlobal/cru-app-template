# Testing

`bin/task check` runs every test with the race detector (`go test -race`), along
with the linters and the other steps. On your own branch, `bin/task check-slice`
runs the tests of the packages you changed (`docs/agents/README.md`).
Database tests need Postgres: run `bin/task db-up` once (`docs/database.md`).

Never weaken, skip or delete a test to get green.

## The four test families

Each has a working example. Keep all four passing as the app grows, and add
to each one when your change touches it.

1. **A two-at-once test for every status change.** Many callers race for the
   same row; exactly one wins, every loser gets a clean error, and the side
   effect happens once. `testkit.Race` releases them together.
   Examples: `internal/tasks/race_test.go` (`TestCompleteTwoAtOnce`), and the
   queue's `TestTwoWorkersOneJob` in `internal/queue/queue_test.go`.
2. **Render every page, and crawl the links.** `internal/web/pages_test.go`
   opens a sample URL for every page route and checks it is a whole HTML page;
   a new page route with no sample fails the test. `TestLinkCrawler` follows
   every link from the home page: each must answer 200, each asset must load,
   and each form must post to a real route.
3. **Boot, then request.** `cmd/server/boot_test.go` builds the real binary,
   runs it the way the platform does, and sends it requests: `serve`
   answers, `worker` finishes a job, and `serve` never migrates.
4. **The API contract.** `internal/web/contract_test.go` holds
   `api/openapi.yaml` and the app to each other: every API route is in the
   document, and real answers match it. A new API route needs the document
   and a row in the test's calls table.

## The web test harness

`internal/web/webtest` runs the real app for a test: a fresh database, the
fakes for outside systems, a real HTTP server and a browser-like client (its
own cookies, redirects not followed).

```go
h := webtest.New(t)
res := h.PostForm("/tasks", url.Values{"title": {"Write the report"}})
// res.Status, res.Body, res.Location()
h.RunJobs()                 // run the queued jobs, as the worker would
h.Notifier                  // the fake outside system: what did the jobs send?
stranger := h.As("")        // a second browser, signed in as nobody
```

Every request is signed in as `webtest.DefaultUser`, through the runtime's own
sign-in:

- On Cloud Run, through the real IAP check, with tokens a fake Google signs
  (`internal/signin/signinfake`).
- On ECS, through a fake gate that reads who the request is from out of a
  header only the harness sends. The app itself has no sign-in on ECS
  (`cmd/server/gate_open.go`), but the web layer's gate is the same on both,
  so its tests still need a request that is refused.

So `h.As(email)` and `h.As("")` work the same on both, and a test that uses
them runs on both.

## Outside systems: an interface and a fake

No test reaches a real outside system. Each one is an interface the app calls,
a real client behind it, and a fake that tests use. `internal/notify` (with
`internal/notify/notifyfake`) is the pattern to copy. Other fakes:
`internal/signin/signinfake` (Google's keys, Cloud Run only) and
`internal/errreport/errreporttest` (records what would go to Flightdeck).

## Tests about the repo itself

`internal/opstest` pins the files that make up the gate: the steps of
`bin/task check`, the linters, the pinned tools, that CI runs only
`bin/task check` and keeps the required check name, the commit hook, the Dockerfile, the Go
version, and the agent tooling. Each rule is written twice, in the gate file
and in its test, so a change to one without the other fails. Change both on
purpose, or neither.
