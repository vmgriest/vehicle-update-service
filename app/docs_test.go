package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestServeOpenAPISpec(t *testing.T) {
	// serveOpenAPISpec reads openapi.yaml relative to the working directory,
	// which is the repository root when the server runs normally but is the
	// app/ package directory under `go test`. t.Chdir fixes that for the
	// duration of this test only, and restores it automatically afterwards.
	root, err := repoRoot()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}
	t.Chdir(root)

	srv := &Server{}

	rec := do(t, srv, http.MethodGet, "/openapi.yaml", "")
	requireStatus(t, rec, http.StatusOK)

	if ct := rec.Header().Get("Content-Type"); ct != "application/yaml" {
		t.Errorf("Content-Type = %q, want application/yaml", ct)
	}
	// Not a full parse -- just enough to catch "the file moved" or "the route
	// serves the wrong thing" without re-implementing a YAML parser here.
	if !strings.HasPrefix(rec.Body.String(), "openapi: 3.1.0") {
		t.Errorf("body does not start with the expected OpenAPI header: %.60q", rec.Body.String())
	}
}

func TestServeDocsPage(t *testing.T) {
	srv := &Server{}

	rec := do(t, srv, http.MethodGet, "/docs", "")
	requireStatus(t, rec, http.StatusOK)

	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `url: "/openapi.yaml"`) {
		t.Error("docs page does not point Swagger UI at /openapi.yaml")
	}
}
