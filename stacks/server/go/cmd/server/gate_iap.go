package main

import (
	"log/slog"

	"__CRU_GO_MODULE__/internal/config"
	"__CRU_GO_MODULE__/internal/signin"
	"__CRU_GO_MODULE__/internal/web"
)

// newGate is the sign-in gate on Cloud Run, where Google IAP signs people
// in before a request reaches the app. Every route but the public ones (/up)
// needs IAP's signed assertion, checked by internal/signin; a refusal is a
// 401 and an iap_rejected log line with the reason.
//
// It refuses to build, so the server does not start, when sign-in is not
// set up (no IAP_AUDIENCE and no dev bypass), or when the dev bypass
// (CRU_IAP_DEV_BYPASS_EMAIL) is asked for anywhere but on a developer
// machine: APP_ENV development, no IAP_AUDIENCE and no Cloud Run marker.
// There is no setting that turns sign-in off.
//
// bin/use-stack keeps this file for Cloud Run. ECS gets gate_open.go.
func newGate(cfg config.Config, getenv func(string) string, log *slog.Logger) (web.Gate, error) {
	s, err := config.LoadSignIn(getenv, cfg.Env)
	if err != nil {
		return nil, err
	}
	v, err := signin.New(signin.Options{
		Audience:    s.IAPAudience,
		DevEmail:    s.DevEmail,
		DevName:     s.DevName,
		Development: cfg.Env == config.Development,
		Log:         log,
	})
	if err != nil {
		return nil, err
	}
	return v, nil
}
