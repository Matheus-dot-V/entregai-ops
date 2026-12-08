// Package api embute a especificação OpenAPI servida pela Admin API.
package api

import _ "embed"

//go:embed openapi.yaml
var openapiYAML []byte

// OpenAPI devolve a especificação embutida.
func OpenAPI() []byte { return openapiYAML }
