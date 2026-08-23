package main

// Shared test setup: helpers every test file uses.
//
// Go runs all _test.go files in a package together, so anything defined here
// is available to validate_test.go and api_test.go without importing.
//
// The integration tests run against a real PostgreSQL, not a mock: most of the
// behaviour worth testing here lives in SQL -- ON CONFLICT, transactions,
// array aggregation -- and a fake would only prove the fake works.
//
//	go test ./... -short   unit tests only, no database
//	go test ./...          everything

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

var (
	testDBOnce sync.Once
	testPool   *pgxpool.Pool
	testDBErr  error
)

// newTestServer returns a Server wired to the test database, with all campaign
// data cleared. The seeded vehicles and feature codes are left in place, so
// every test starts from the same known fixture.
func newTestServer(t *testing.T) *Server {
	t.Helper()

	// t.Helper() tells Go this is a helper, so a failure reported here points
	// at the calling test's line rather than this file's.
	if testing.Short() {
		t.Skip("skipping: needs PostgreSQL (run without -short)")
	}

	// sync.Once guarantees setup runs exactly once no matter how many tests
	// call this, so the schema and seed happen a single time per `go test` run.
	testDBOnce.Do(func() { testPool, testDBErr = setupTestDB() })
	if testDBErr != nil {
		t.Fatalf("test database unavailable: %v\n\nIs `docker compose up -d` running?", testDBErr)
	}

	// Campaigns cascade to their target codes and vehicle assignments, so this
	// one delete resets everything a test could have written.
	if _, err := testPool.Exec(context.Background(), `DELETE FROM campaigns`); err != nil {
		t.Fatalf("reset campaigns: %v", err)
	}

	return &Server{store: &Store{pool: testPool}}
}

// setupTestDB connects to the test database, applies the schema, and seeds it.
//
// `go test` runs with the working directory set to the package (app/), not the
// repository root, so neither .env nor data/vehicles.json is where the running
// server would find them. Everything here is resolved from the module root
// instead.
func setupTestDB() (*pgxpool.Pool, error) {
	root, err := repoRoot()
	if err != nil {
		return nil, err
	}
	_ = godotenv.Load(filepath.Join(root, ".env"))

	dsn, err := testDSN()
	if err != nil {
		return nil, err
	}

	// connectDB and runSeed both read these, so point them at the test
	// database and the real fixture file.
	if err := os.Setenv("DATABASE_URL", dsn); err != nil {
		return nil, fmt.Errorf("set DATABASE_URL: %w", err)
	}
	if err := os.Setenv("SEED_FILE", filepath.Join(root, "data", "vehicles.json")); err != nil {
		return nil, fmt.Errorf("set SEED_FILE: %w", err)
	}

	ctx := context.Background()
	pool, err := connectDB(ctx) // also applies schema.sql
	if err != nil {
		return nil, err
	}

	// Start from empty, then load the real 25-vehicle fixture so tests can
	// assert against the data the assignment describes.
	if _, err := pool.Exec(ctx, `TRUNCATE campaigns, vehicles, feature_codes CASCADE`); err != nil {
		pool.Close()
		return nil, fmt.Errorf("truncate: %w", err)
	}
	if err := runSeed(); err != nil {
		pool.Close()
		return nil, fmt.Errorf("seed: %w", err)
	}

	return pool, nil
}

// testDSN builds the connection string for the throwaway test database.
//
// It refuses to return the development database: these tests truncate tables,
// and a misconfigured .env must not be able to wipe real data.
func testDSN() (string, error) {
	if raw := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL")); raw != "" {
		return raw, nil
	}

	devDB := env("POSTGRES_DB", "ota")
	testDB := env("TEST_DB_NAME", "ota_test")
	if testDB == devDB {
		return "", fmt.Errorf("TEST_DB_NAME (%q) must differ from POSTGRES_DB (%q)", testDB, devDB)
	}

	password := os.Getenv("POSTGRES_PASSWORD")
	if password == "" {
		return "", fmt.Errorf("POSTGRES_PASSWORD is not set (copy .env.example to .env)")
	}

	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s",
		env("POSTGRES_USER", "ota"), password,
		env("DB_HOST", "localhost"), env("POSTGRES_PORT", "5433"),
		testDB, env("DB_SSLMODE", "disable")), nil
}

// repoRoot walks up from the working directory until it finds go.mod.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above %s", dir)
		}
		dir = parent
	}
}

// do sends a request through the real routing table and returns the response.
func do(t *testing.T, srv *Server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()

	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}

	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	return rec
}

// decodeBody unmarshals a JSON response, failing the test if it will not parse.
//
// The [T any] makes this a generic function: decodeBody[Campaign](t, rec)
// returns a Campaign, decodeBody[[]Vehicle](t, rec) returns a slice of
// Vehicles. Without generics this would need one helper per type, or would
// return `any` and force every caller to type-assert.
func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return v
}

// requireStatus fails the test unless the response has the expected status,
// printing the body so a mismatch says why rather than just what.
func requireStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d\nbody: %s", rec.Code, want, rec.Body.String())
	}
}

// requireError checks a failed response carries a non-empty error message.
func requireError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int) string {
	t.Helper()
	requireStatus(t, rec, wantStatus)

	body := decodeBody[errorResponse](t, rec)
	if strings.TrimSpace(body.Error) == "" {
		t.Fatalf("error response has no message: %s", rec.Body.String())
	}
	return body.Error
}

// countCampaigns is how the "created nothing" assertions are made.
func countCampaigns(t *testing.T, srv *Server) int {
	t.Helper()
	rec := do(t, srv, http.MethodGet, "/campaigns", "")
	requireStatus(t, rec, http.StatusOK)
	return len(decodeBody[[]Campaign](t, rec))
}
