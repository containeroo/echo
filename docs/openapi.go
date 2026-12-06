// Package apidocs embeds Echo's versioned REST API contract.
package apidocs

import (
	_ "embed"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// source is the single OpenAPI specification also published in the documentation.
//
//go:embed openapi.yaml
var source []byte

// apiServer describes the deployment-specific API base address.
type apiServer struct {
	// URL is the base address of the versioned API.
	URL string `yaml:"url"`
}

// Specification returns the OpenAPI document with the deployment's API base address.
func Specification(base string) ([]byte, error) {
	var document map[string]any
	if err := yaml.Unmarshal(source, &document); err != nil {
		return nil, fmt.Errorf("parse OpenAPI document: %w", err)
	}
	document["servers"] = []apiServer{{URL: strings.TrimRight(base, "/") + "/api/v1"}}
	return yaml.Marshal(document)
}
