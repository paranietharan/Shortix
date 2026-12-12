package api

import _ "embed"

// OpenAPISpec contains the canonical OpenAPI 3.0.3 specification for Shortix API.
//
//go:embed openapi.yaml
var OpenAPISpec []byte
