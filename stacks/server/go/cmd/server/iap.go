package main

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/CruGlobal/cru-iap/cruiap"

	"__CRU_GO_MODULE__/internal/web"
)

// errIAPRejected is iapGate's refusal. The reason is in the log line.
var errIAPRejected = errors.New("iap: rejected")

// iapGate is the IAP sign-in gate, a web.Gate: every route but the public
// ones (/up) needs IAP's signed assertion, or the dev bypass on a developer
// machine, else 401.
type iapGate struct {
	log *slog.Logger
}

// Who implements web.Gate.
func (g iapGate) Who(r *http.Request) (web.Identity, error) {
	result, bypassed := cruiap.DevBypass()
	if !bypassed {
		result = cruiap.VerifyRequest(r.Context(), r, cruiap.WithLogger(g.log))
	}
	if !result.OK {
		g.log.WarnContext(r.Context(), "iap_rejected", "reason", result.Reason, "path", r.URL.Path)
		return web.Identity{}, errIAPRejected
	}
	return web.Identity{Email: result.Email, Name: result.Name}, nil
}
