package main

import (
	"log/slog"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/web"
)

// newGate is the sign-in gate on ECS, and there is none: ECS has nothing
// in front of the app that signs people in. So every page, form and API
// route is open to anyone who can reach the load balancer, and handlers see
// no signed-in person.
//
// This is on purpose, and it is not safe for real data. Before the app
// holds any, replace web.NoSignIn here with a real web.Gate (see
// internal/web/gate.go), for example one that checks a signed header from
// the load balancer.
//
// bin/use-stack keeps this file for ECS. Cloud Run gets gate_iap.go.
func newGate(config.Config, func(string) string, *slog.Logger) (web.Gate, error) {
	return web.NoSignIn{}, nil
}
