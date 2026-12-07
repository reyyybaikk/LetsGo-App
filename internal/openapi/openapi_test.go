package openapi

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestOpenAPIContractParsesWithSingleSchemaSection(t *testing.T) {
	contents, err := os.ReadFile("../../openapi.yaml")
	if err != nil {
		t.Fatalf("read OpenAPI contract: %v", err)
	}

	var document struct {
		OpenAPI    string `yaml:"openapi"`
		Components struct {
			Schemas map[string]yaml.Node `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(contents, &document); err != nil {
		t.Fatalf("parse OpenAPI YAML: %v", err)
	}
	if document.OpenAPI != "3.1.0" {
		t.Fatalf("openapi = %q, want 3.1.0", document.OpenAPI)
	}
	if _, ok := document.Components.Schemas["ApiError"]; !ok {
		t.Fatal("components.schemas.ApiError is missing")
	}
	if _, ok := document.Components.Schemas["User"]; !ok {
		t.Fatal("components.schemas.User is missing")
	}
}
