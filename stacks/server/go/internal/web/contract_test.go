package web_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"__CRU_GO_MODULE__/api"
	"__CRU_GO_MODULE__/internal/web"
	"__CRU_GO_MODULE__/internal/web/webtest"
)

// TestOpenAPIContract holds api/openapi.yaml and the app to each other:
//
//  1. the document is valid OpenAPI;
//  2. every API route is in the document and every operation in the
//     document is an API route;
//  3. real responses match the status, content type and schema documented.
//
// A new API route needs a row in the calls table below.
func TestOpenAPIContract(t *testing.T) {
	ctx := context.Background()
	doc, err := openapi3.NewLoader().LoadFromData(api.Spec)
	if err != nil {
		t.Fatalf("load api/openapi.yaml: %v", err)
	}
	if err := doc.Validate(ctx); err != nil {
		t.Fatalf("api/openapi.yaml is not valid: %v", err)
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}

	h := webtest.New(t)
	seed(t, h)
	down := webtest.New(t, func(d *web.Deps) {
		d.Ping = func(context.Context) error { return errors.New("down") }
	})

	documented := map[string]bool{}
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			documented[method+" "+path] = true
		}
	}
	served := map[string]bool{}
	for _, rt := range h.App.Routes() {
		if rt.Kind != web.KindAPI {
			continue
		}
		served[rt.Pattern()] = true
		if !documented[rt.Pattern()] {
			t.Errorf("API route %q is not in api/openapi.yaml", rt.Pattern())
		}
	}
	for op := range documented {
		if !served[op] {
			t.Errorf("api/openapi.yaml documents %q, which is not an API route", op)
		}
	}

	// Every documented status of every operation, asked for real.
	calls := []struct {
		app        *webtest.Harness
		path       string
		wantStatus int
	}{
		{h, "/up", http.StatusOK},
		{down, "/up", http.StatusServiceUnavailable},
		{h, "/api/tasks", http.StatusOK},
		{h.As(""), "/api/tasks", http.StatusUnauthorized},
	}
	covered := map[string]bool{}
	for _, call := range calls {
		res := call.app.Get(call.path)
		if res.Status != call.wantStatus {
			t.Errorf("GET %s: status %d, want %d", call.path, res.Status, call.wantStatus)
			continue
		}
		covered["GET "+call.path] = true
		if err := validate(ctx, router, call.path, res); err != nil {
			t.Errorf("GET %s (%d) does not match the contract: %v\n%s", call.path, res.Status, err, res.Body)
		}
	}
	for op := range documented {
		if !covered[op] {
			t.Errorf("no real call checks %q; add one to the calls table", op)
		}
	}
}

// validate checks one real answer against the document.
func validate(ctx context.Context, router routers.Router, path string, res webtest.Result) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://app.test"+path, nil)
	if err != nil {
		return err
	}
	route, params, err := router.FindRoute(req)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		return errors.New("Content-Type is " + res.Header.Get("Content-Type"))
	}
	return openapi3filter.ValidateResponse(ctx, &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
		Status:                 res.Status,
		Header:                 res.Header,
		Body:                   io.NopCloser(bytes.NewReader([]byte(res.Body))),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	})
}
