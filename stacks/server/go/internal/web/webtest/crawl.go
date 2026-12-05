package webtest

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// maxCrawlPages stops a crawl that found a link loop with fresh URLs.
const maxCrawlPages = 500

// ref is one URL a page points at.
type ref struct {
	// kind is "link" (a href: followed), "asset" (stylesheet, script or
	// image: fetched) or "form" (action: matched against the route table).
	kind   string
	method string
	target string
}

// Crawl opens each start path and follows every link it finds on the app's
// own pages. It fails the test for a link or asset that does not answer 200
// and for a form whose method and action match no route, naming the page
// that held it. It returns the pages it visited, sorted.
func (h *Harness) Crawl(starts ...string) []string {
	h.T.Helper()
	routes := http.NewServeMux()
	for _, rt := range h.App.Routes() {
		routes.Handle(rt.Pattern(), http.NotFoundHandler())
	}
	seen := map[string]bool{}
	assets := map[string]bool{}
	queue := append([]string(nil), starts...)
	for len(queue) > 0 {
		page := queue[0]
		queue = queue[1:]
		if seen[page] {
			continue
		}
		if len(seen) >= maxCrawlPages {
			h.T.Fatalf("crawl: more than %d pages; is there a link loop?", maxCrawlPages)
		}
		seen[page] = true
		res := h.Get(page)
		if res.Status != http.StatusOK {
			h.T.Errorf("crawl: GET %s answered %d", page, res.Status)
			continue
		}
		if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
			continue
		}
		refs, err := refsIn(res.Body)
		if err != nil {
			h.T.Errorf("crawl: %s is not HTML that parses: %v", page, err)
			continue
		}
		for _, r := range refs {
			target, ok := sameSite(page, r.target)
			if !ok {
				continue
			}
			switch r.kind {
			case "link":
				if !seen[target] {
					if got := h.Get(target).Status; got != http.StatusOK {
						h.T.Errorf("crawl: %s links to %s, which answered %d", page, target, got)
						seen[target] = true
						continue
					}
					queue = append(queue, target)
				}
			case "asset":
				if !assets[target] {
					assets[target] = true
					if got := h.Get(target).Status; got != http.StatusOK {
						h.T.Errorf("crawl: %s uses %s, which answered %d", page, target, got)
					}
				}
			case "form":
				req := httptest.NewRequestWithContext(h.T.Context(), r.method, target, nil)
				if _, pattern := routes.Handler(req); pattern == "" {
					h.T.Errorf("crawl: %s has a form for %s %s, which matches no route", page, r.method, target)
				}
			}
		}
	}
	visited := make([]string, 0, len(seen))
	for page := range seen {
		visited = append(visited, page)
	}
	slices.Sort(visited)
	return visited
}

// refsIn lists what an HTML page points at.
func refsIn(body string) ([]ref, error) {
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	var refs []ref
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "a":
			if v, ok := attr(n, "href"); ok {
				refs = append(refs, ref{kind: "link", target: v})
			}
		case "link":
			if v, ok := attr(n, "href"); ok {
				refs = append(refs, ref{kind: "asset", target: v})
			}
		case "script", "img":
			if v, ok := attr(n, "src"); ok {
				refs = append(refs, ref{kind: "asset", target: v})
			}
		case "form":
			method := http.MethodGet
			if v, ok := attr(n, "method"); ok && v != "" {
				method = strings.ToUpper(v)
			}
			action, _ := attr(n, "action")
			refs = append(refs, ref{kind: "form", method: method, target: action})
		}
	}
	return refs, nil
}

func attr(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val, true
		}
	}
	return "", false
}

// sameSite resolves target against the page it was found on and returns its
// path and query. It is false for another host, another scheme (mailto:)
// and a bare fragment.
func sameSite(page, target string) (string, bool) {
	if strings.HasPrefix(target, "#") {
		return "", false
	}
	base, err := url.Parse(page)
	if err != nil {
		return "", false
	}
	u, err := base.Parse(target)
	if err != nil || u.Host != "" || u.Scheme != "" {
		return "", false
	}
	u.Fragment = ""
	return u.RequestURI(), true
}
