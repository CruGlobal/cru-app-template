// Package api holds the OpenAPI contract for the app's JSON routes. The
// contract test (internal/web) checks it against real responses and against
// the route table, in both directions.
package api

import _ "embed"

// Spec is api/openapi.yaml, served at /openapi.yaml.
//
//go:embed openapi.yaml
var Spec []byte
