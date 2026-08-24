package main

import (
	"log"
	"net/http"
	"os"
)

// Serves the API's own documentation: the raw OpenAPI spec, and a Swagger UI
// page that renders it.
//
// openapi.yaml lives at the repository root and is read from disk on every
// request, the same way seed.go reads data/vehicles.json -- both are content
// an operator may edit without recompiling, and both rely on the server being
// run from the repository root (see the note on SEED_FILE in main.go).
// schema.sql, by contrast, is embedded, because it is part of the program's
// behaviour rather than documentation about it.

// GET /openapi.yaml
func serveOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	data, err := os.ReadFile("openapi.yaml")
	if err != nil {
		log.Printf("read openapi.yaml: %v", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/yaml")
	_, _ = w.Write(data)
}

// GET /docs
//
// Swagger UI is loaded from a CDN rather than vendored, so viewing the docs
// needs outbound internet access even though calling the API itself does not.
// That is a reasonable trade for a project this size: no JS toolchain, no
// binary assets to embed, and no version of the 20+ files Swagger UI ships
// with to keep in sync by hand.
//
// The version is pinned (not "latest") for the same reason every other
// dependency here is pinned: a page that renders differently on every visit
// is not a page anyone can rely on.
const docsPage = `<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <title>OTA Campaign API</title>
  <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.32.14/swagger-ui.css">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.32.14/swagger-ui-bundle.js"></script>
  <script>
    window.onload = () => SwaggerUIBundle({
      url: "/openapi.yaml",
      dom_id: "#swagger-ui",
    });
  </script>
</body>
</html>`

func serveDocsPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(docsPage))
}
