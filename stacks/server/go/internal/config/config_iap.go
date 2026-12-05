package config

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/CruGlobal/cru-iap/cruiap"
)

// SignIn is the sign-in settings of an app behind Google IAP (Cloud Run).
// bin/use-stack leaves this file out of an ECS app, which has no sign-in.
type SignIn struct {
	// IAPAudience is IAP_AUDIENCE: the resource path Google IAP signs
	// sign-in tokens for. `server serve` needs it everywhere but on a
	// developer machine that uses the bypass below.
	IAPAudience string
	// DevEmail is CRU_IAP_DEV_BYPASS_EMAIL: the local development bypass.
	// Every request is signed in as this person and no IAP header is
	// checked. LoadSignIn refuses it unless APP_ENV is development, and
	// unless IAP_AUDIENCE and every cloud runtime marker (K_SERVICE and the
	// like) are unset.
	DevEmail string
	// DevName is CRU_IAP_DEV_BYPASS_NAME, the bypass person's display name
	// (optional).
	DevName string
}

// LoadSignIn reads the sign-in settings from getenv. env is the app's
// Config.Env, since the bypass is for development only.
func LoadSignIn(getenv func(string) string, env Env) (SignIn, error) {
	s := SignIn{IAPAudience: strings.TrimSpace(getenv("IAP_AUDIENCE"))}
	if strings.TrimSpace(getenv(cruiap.DevBypassEmailVar)) == "" {
		return s, nil
	}
	if env != Development {
		return SignIn{}, fmt.Errorf("%s is set, and the sign-in bypass is refused unless APP_ENV is development (it is %s)", cruiap.DevBypassEmailVar, env)
	}
	// cruiap's own rules: an email address, no IAP_AUDIENCE, and no marker
	// of a cloud runtime in the environment.
	who, ok := cruiap.DevBypass(cruiap.WithDevBypassEnv(getenv), cruiap.WithDevBypassLogger(slog.New(slog.DiscardHandler)))
	if !ok {
		return SignIn{}, fmt.Errorf("%s is refused: it must be an email address, IAP_AUDIENCE must be unset, and the app must not run in a cloud runtime (%s)",
			cruiap.DevBypassEmailVar, strings.Join(cruiap.CloudMarkers, ", "))
	}
	s.DevEmail, s.DevName = who.Email, who.Name
	return s, nil
}
