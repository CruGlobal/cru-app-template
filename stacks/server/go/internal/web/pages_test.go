package web_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"__CRU_GO_MODULE__/internal/model"
	"__CRU_GO_MODULE__/internal/web"
	"__CRU_GO_MODULE__/internal/web/views"
	"__CRU_GO_MODULE__/internal/web/webtest"
)

// seed adds one open and one done task, so pages render both states.
func seed(t *testing.T, h *webtest.Harness) (open, done model.Task) {
	t.Helper()
	ctx := t.Context()
	open, err := h.Tasks.Create(ctx, "Write the plan")
	if err != nil {
		t.Fatal(err)
	}
	done, err = h.Tasks.Create(ctx, "Read the old app")
	if err != nil {
		t.Fatal(err)
	}
	done, err = h.Tasks.Complete(ctx, done.ID)
	if err != nil {
		t.Fatal(err)
	}
	return open, done
}

// TestRenderEveryPage opens a sample URL for every page route and checks it
// is a whole HTML page. A new page route with no sample fails the test, so
// no page can go unrendered.
func TestRenderEveryPage(t *testing.T) {
	h := webtest.New(t)
	open, done := seed(t, h)

	// One or more sample URLs per page route, keyed by its mux pattern.
	samples := map[string][]string{
		"GET /{$}":        {"/"},
		"GET /tasks/{id}": {views.TaskPath(open.ID), views.TaskPath(done.ID)},
	}
	for _, rt := range h.App.Routes() {
		if rt.Kind != web.KindPage {
			continue
		}
		urls := samples[rt.Pattern()]
		if len(urls) == 0 {
			t.Errorf("page route %q has no sample URL in this test; add one", rt.Pattern())
		}
		for _, u := range urls {
			checkPage(t, h, u, http.StatusOK)
		}
		delete(samples, rt.Pattern())
	}
	for pattern := range samples {
		t.Errorf("sample for %q matches no page route; remove it", pattern)
	}
	// The error page is a page too.
	checkPage(t, h, "/no-such-page", http.StatusNotFound)
}

// checkPage requires a full HTML document with a title and one h1.
func checkPage(t *testing.T, h *webtest.Harness, path string, wantStatus int) {
	t.Helper()
	res := h.Get(path)
	if res.Status != wantStatus {
		t.Errorf("GET %s: status %d, want %d", path, res.Status, wantStatus)
		return
	}
	if ct := res.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("GET %s: Content-Type %q", path, ct)
	}
	if !strings.HasPrefix(res.Body, "<!doctype html>") && !strings.HasPrefix(res.Body, "<!DOCTYPE html>") {
		t.Errorf("GET %s: does not start with a doctype", path)
	}
	doc, err := html.Parse(strings.NewReader(res.Body))
	if err != nil {
		t.Errorf("GET %s: %v", path, err)
		return
	}
	var title string
	h1 := 0
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "title":
			if n.FirstChild != nil {
				title = strings.TrimSpace(n.FirstChild.Data)
			}
		case "h1":
			h1++
		}
	}
	if title == "" {
		t.Errorf("GET %s: empty <title>", path)
	}
	if h1 != 1 {
		t.Errorf("GET %s: %d <h1> elements, want 1", path, h1)
	}
}

// TestLinkCrawler follows every link from the home page: each must answer
// 200, each asset must load and each form must post to a real route.
func TestLinkCrawler(t *testing.T) {
	h := webtest.New(t)
	open, done := seed(t, h)
	visited := h.Crawl("/")
	for _, want := range []string{"/", views.TaskPath(open.ID), views.TaskPath(done.ID)} {
		if !slices.Contains(visited, want) {
			t.Errorf("the crawl never reached %s (visited %v)", want, visited)
		}
	}
}
