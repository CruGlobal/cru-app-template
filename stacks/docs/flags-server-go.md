The Go client, [`github.com/CruGlobal/cru-flags`](https://github.com/CruGlobal/cru-flags),
is already wired in. `internal/flags` is the only package that imports it (the
linter refuses it anywhere else). The rest of the app reads a flag through a
`flags.Flags` (handlers through the smaller `web.Flags`), for example:

```go
if a.flagOn(flags.ExampleTaskSummary) {
	// the new work
}
```

- The settings come through `internal/config` (`config_flags.go`):
  `CRU_FLAGS_URL`, and `CRU_FLAGS_REFRESH_MODE` to override the refresh mode.
  Without `CRU_FLAGS_URL` (on your machine, in CI and in tests) no client is
  built and every flag reads off.
- `cmd/server/flags.go` builds the client for each role and waits up to 3
  seconds for the first fetch, so the first requests after a deploy see real
  flags.
- The web role refreshes on demand, on Cloud Run and on ECS: Cloud Run gives
  a web service CPU only during requests, so it refreshes before a request,
  at most once every 30 seconds. The worker keeps its CPU and polls in the background.
- To test both sides of a flag, give the app an `internal/flags/flagsfake`, as
  `internal/web/flags_test.go` does.
