package web_test

import (
	"strings"
	"testing"

	"__CRU_GO_MODULE__/internal/flags"
	"__CRU_GO_MODULE__/internal/flags/flagsfake"
	"__CRU_GO_MODULE__/internal/web"
	"__CRU_GO_MODULE__/internal/web/webtest"
)

// withFlags is the harness option that hands the app a fake flag service.
func withFlags(f flags.Flags) func(*web.Deps) {
	return func(d *web.Deps) { d.Flags = f }
}

// The example flag, both sides. Copy this pair for every flag: the page as
// it was with the flag off, the new work with it on.

func TestExampleFlagOff(t *testing.T) {
	for name, h := range map[string]*webtest.Harness{
		"no flags at all": webtest.New(t),
		"flag off":        webtest.New(t, withFlags(flagsfake.New())),
	} {
		seed(t, h)
		res := h.Get("/")
		if res.Status != 200 || strings.Contains(res.Body, `class="summary"`) {
			t.Errorf("%s: GET / must not show the summary: %d\n%s", name, res.Status, res.Body)
		}
	}
}

func TestExampleFlagOn(t *testing.T) {
	h := webtest.New(t, withFlags(flagsfake.New(flags.ExampleTaskSummary)))
	seed(t, h)
	res := h.Get("/")
	if res.Status != 200 || !strings.Contains(res.Body, `<p class="summary">1 open</p>`) {
		t.Fatalf("GET / must show one open task: %d\n%s", res.Status, res.Body)
	}
}
