package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// maxFormBytes bounds a form body. It only stops a runaway client.
const maxFormBytes = 1 << 20

// Form is a parsed urlencoded request body. Values come back trimmed. When
// the old app's parameter rules matter (nested keys, last value wins, how a
// bad number is read), this is the one place to port them.
type Form struct {
	values url.Values
}

// Get returns the first value for key with spaces trimmed, or "".
func (f Form) Get(key string) string { return strings.TrimSpace(f.values.Get(key)) }

// Has reports whether key was sent at all, even empty.
func (f Form) Has(key string) bool { return f.values.Has(key) }

// All returns every value for key, trimmed, in the order sent.
func (f Form) All(key string) []string {
	out := make([]string, 0, len(f.values[key]))
	for _, v := range f.values[key] {
		out = append(out, strings.TrimSpace(v))
	}
	return out
}

// Int returns key as a whole number; false when it is missing or not one.
func (f Form) Int(key string) (int64, bool) {
	n, err := strconv.ParseInt(f.Get(key), 10, 64)
	return n, err == nil
}

// Bool reports whether a checkbox style field is on.
func (f Form) Bool(key string) bool {
	switch strings.ToLower(f.Get(key)) {
	case "1", "true", "on", "yes":
		return true
	}
	return false
}

// Form parses the request body once and caches it. Only the body counts:
// query parameters never fill in for a missing form field. A body that is
// malformed or too large is a 400.
func (c *Ctx) Form() (Form, error) {
	if c.form != nil {
		return *c.form, nil
	}
	c.R.Body = http.MaxBytesReader(nil, c.R.Body, maxFormBytes)
	if err := c.R.ParseForm(); err != nil {
		return Form{}, Error(http.StatusBadRequest, "The form could not be read")
	}
	f := Form{values: c.R.PostForm}
	c.form = &f
	return f, nil
}
