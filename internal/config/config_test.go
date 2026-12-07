package config

import (
	"reflect"
	"testing"
)

func TestParseCORSOriginsAcceptsOnlySpecificOrigins(t *testing.T) {
	got, err := ParseCORSOrigins(" https://app.example.com,https://app.example.com/,http://localhost:3000 ")
	if err != nil {
		t.Fatalf("ParseCORSOrigins() error = %v", err)
	}
	want := []string{"https://app.example.com", "http://localhost:3000"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseCORSOrigins() = %#v, want %#v", got, want)
	}

	for _, invalid := range []string{
		"*",
		"https://*.example.com",
		"https://user:password@example.com",
		"https://example.com/path",
		"https://example.com?query=1",
	} {
		if _, err := ParseCORSOrigins(invalid); err == nil {
			t.Errorf("ParseCORSOrigins(%q) error = nil, want error", invalid)
		}
	}
}
