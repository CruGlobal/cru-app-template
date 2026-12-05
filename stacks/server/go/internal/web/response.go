package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/a-h/templ"
)

// Response is what a handler returns: a page, a redirect or JSON. The
// adapter renders it fully before writing anything, so a template error
// becomes a clean 500 and never half a page.
type Response struct {
	status    int
	location  string
	component templ.Component
	json      any
}

// Page answers 200 with an HTML component.
func Page(c templ.Component) Response { return Response{status: http.StatusOK, component: c} }

// Redirect answers 303 See Other, the right status after a form post.
func Redirect(to string) Response { return Response{status: http.StatusSeeOther, location: to} }

// JSON answers status with v encoded as JSON.
func JSON(status int, v any) Response { return Response{status: status, json: v} }

// WithStatus changes the status of a page (for example 422 for a form with
// errors).
func (r Response) WithStatus(status int) Response {
	r.status = status
	return r
}

// render returns the body and its content type.
func (r Response) render(ctx context.Context) (body []byte, contentType string, err error) {
	switch {
	case r.component != nil:
		var buf bytes.Buffer
		if err := r.component.Render(ctx, &buf); err != nil {
			return nil, "", fmt.Errorf("web: render page: %w", err)
		}
		return buf.Bytes(), "text/html; charset=utf-8", nil
	case r.json != nil:
		b, err := json.Marshal(r.json)
		if err != nil {
			return nil, "", fmt.Errorf("web: encode json: %w", err)
		}
		return b, "application/json", nil
	}
	return nil, "", nil
}

// HTTPError is an error a handler returns to answer with a status and a
// short message a person may read. Any other error is a 500 whose detail is
// logged and never shown.
type HTTPError struct {
	Status  int
	Message string
}

// Error implements error.
func (e *HTTPError) Error() string { return fmt.Sprintf("%d %s", e.Status, e.Message) }

// Error builds an HTTPError.
func Error(status int, message string) *HTTPError {
	return &HTTPError{Status: status, Message: message}
}

// NotFound is the 404 every handler returns for a missing record.
func NotFound() *HTTPError { return Error(http.StatusNotFound, "Page not found") }
