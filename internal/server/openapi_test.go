package server

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestOpenAPIRoutesExist checks that every operation in openapi.yaml is
// served. Anonymous calls must reach the handler (401, or 200 for public
// endpoints), never the generic "no such endpoint" fallback or a 405.
func TestOpenAPIRoutesExist(t *testing.T) {
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openAPISpec, &spec); err != nil {
		t.Fatal(err)
	}
	h := newAPI(t)
	param := regexp.MustCompile(`\{[^}]+\}`)
	n := 0
	for path, ops := range spec.Paths {
		for method := range ops {
			if method == "parameters" || method == "servers" {
				continue
			}
			n++
			prefix := "/api/v1"
			if strings.HasPrefix(path, "/hooks/") {
				prefix = "" // served outside the API base path
			}
			url := prefix + param.ReplaceAllStringFunc(path, func(p string) string {
				if p == "{type}" {
					return "user"
				}
				if p == "{key}" {
					return "PAY"
				}
				return "00000000-0000-0000-0000-000000000000"
			})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(strings.ToUpper(method), url, nil))
			if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusOK {
				t.Errorf("%s %s: got %d %s", strings.ToUpper(method), path, rec.Code, rec.Body)
			}
		}
	}
	if n < 15 {
		t.Fatalf("only %d operations found; is the spec parsed?", n)
	}
}
