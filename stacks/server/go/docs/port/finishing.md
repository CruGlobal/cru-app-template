# Finishing the port

When the port is done and the old app is switched off, this repo becomes a
normal app: a new app, with the feature-flag client wired in. That is one small
pull request with these steps. (`bin/use-stack` is gone after activation, so
they are written out here.)

1. **Flip the mode.** Write `new` in `.cru-mode`, and replace line 3 of
   `AGENTS.md` with:

   ```
   **This repo is a new app** (`.cru-mode` says `new`). Unfinished work merges dark behind a feature flag.
   ```

   `internal/opstest` (`TestModeAgrees`) fails until the two agree, and until
   steps 2, 3, 4 and 6 are done too: it checks the flag files, the client in
   `go.mod`, the lint rule and that `docs/port/` is gone.

2. **Add the flag files back.** Copy them from the Go server stack in
   [cru-app-template](https://github.com/CruGlobal/cru-app-template)
   (`stacks/server/go/`), at the same paths:

   - `internal/flags/` (the whole folder)
   - `internal/config/config_flags.go` and `config_flags_test.go`
   - `cmd/server/flags.go` and `flags_test.go`
   - `internal/web/flags.go` and `flags_test.go`

   Then delete `cmd/server/flags_none.go` and `internal/web/flags_none.go`,
   which they replace. The template's files name the module with a
   placeholder (it is in their import lines); replace it with this repo's
   module path, the first line of `go.mod`. If the template's files have
   moved on, take the ones that fit this repo's code.

3. **Add the client.** `go get github.com/CruGlobal/cru-flags@<the version the
   template's go.mod names>`, then `bin/task tidy`.

4. **Swap the lint rule.** In `.golangci.yml`, replace the
   `no-flags-in-a-port` rule under `depguard` with:

   ```yaml
        # A new app: only internal/flags talks to the flag service. The rest
        # of the app asks a flags.Flags.
        flag-client:
          files:
            - $all
            - "!**/internal/flags/*.go"
          deny:
            - pkg: github.com/CruGlobal/cru-flags
              desc: only internal/flags imports the flag client; read flags through a flags.Flags
   ```

5. **Update the agent docs.** In `AGENTS.md`, replace the "Port rules"
   paragraph with the "Feature flags are wired in" paragraph (it is in the
   template's `bin/use-stack`, in the text it writes for a new app), and the
   port note at the end of the "Feature flags" section with the template's
   `stacks/docs/flags-server-go.md`. Then remove `docs/port/` from the docs
   list in `AGENTS.md`.

6. **Archive this folder**, so the decisions and differences stay findable:
   `git mv docs/port docs/archive/port`. A new app must have no `docs/port/`.

7. Run `bin/task check`, and open the pull request (`chore: finish the port`).
