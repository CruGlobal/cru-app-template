package web

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	"__CRU_GO_MODULE__/internal/web/views"
)

// Ctx is one request as a handler sees it.
type Ctx struct {
	App *App
	R   *http.Request
	// Session is the cookie session. The adapter saves it after the handler
	// returns, on success and on error alike.
	Session *Session
	// User is the signed-in person. It is the zero Identity on a route
	// marked Public, and on every route under NoSignIn.
	User Identity
	Log  *slog.Logger

	form *Form
}

// Context is the request's context.
func (c *Ctx) Context() context.Context { return c.R.Context() }

// PathID reads a path value such as {id} as a positive whole number.
// Anything else is a 404, the same as a record that does not exist.
func (c *Ctx) PathID(name string) (int64, error) {
	n, err := strconv.ParseInt(c.R.PathValue(name), 10, 64)
	if err != nil || n <= 0 {
		return 0, NotFound()
	}
	return n, nil
}

// Flash queues a message for the next page.
func (c *Ctx) Flash(kind views.FlashKind, message string) { c.Session.AddFlash(kind, message) }

// Layout builds what every page shares. It takes the waiting flash messages
// out of the session, so call it once, when the page is sure to render.
func (c *Ctx) Layout(title string) views.Layout {
	return views.Layout{Title: title, Flashes: c.Session.TakeFlashes(), AssetVersion: c.App.assetVersion, UserEmail: c.User.Email}
}
