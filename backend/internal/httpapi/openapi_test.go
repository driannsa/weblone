package httpapi

// OpenAPI drift check (§3.7): every path documented in
// openapi.yaml must be registered by the code, and every
// registered /api route must be documented. Route literals are
// scanned from the non-test sources of this package and the mal
// package (which registers its own routes on the same mux).

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	specPathRe  = regexp.MustCompile(`(?m)^  (/\S+):$`)
	routePathRe = regexp.MustCompile(`"(?:GET|POST|PUT|DELETE) (/\S+)"`)
)

func codeRoutes(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, dir := range []string{".", "../mal"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range routePathRe.FindAllStringSubmatch(string(b), -1) {
				out[m[1]] = true
			}
		}
	}
	return out
}

func TestOpenAPISpecMatchesRoutes(t *testing.T) {
	b, err := os.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spec := string(b)
	if !strings.HasPrefix(spec, "openapi: 3") {
		t.Fatal("spec does not declare OpenAPI 3")
	}
	routes := codeRoutes(t)
	specPaths := map[string]bool{}
	for _, m := range specPathRe.FindAllStringSubmatch(spec, -1) {
		specPaths[m[1]] = true
	}
	// Spec -> code: no documented-but-unimplemented paths.
	for p := range specPaths {
		if !routes[p] {
			t.Errorf("spec documents %s but no route registers it", p)
		}
	}
	// Code -> spec: every registered API route is documented.
	// Exempt: the docs/spec endpoints themselves and the static
	// shell/APK handlers.
	exempt := map[string]bool{
		"/api/openapi.yaml": true, "/api/docs": true,
	}
	for p := range routes {
		if exempt[p] || !strings.HasPrefix(p, "/api/") && p != "/metrics" && p != "/img" {
			continue
		}
		if !specPaths[p] {
			t.Errorf("route %s is registered but missing from openapi.yaml", p)
		}
	}
}
