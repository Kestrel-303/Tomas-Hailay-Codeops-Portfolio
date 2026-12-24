// Package docs embeds the OpenAPI document so the binary serves the same
// spec that is checked into the repository.
package docs

import _ "embed"

// OpenAPI is openapi.yaml as bytes.
//
//go:embed openapi.yaml
var OpenAPI []byte
