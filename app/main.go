// An API for managing over-the-air software update campaigns for vehicles.
//
// All the Go code lives in this one package, under app/. Each file has one job:
//
//	main.go      startup: config, database, routes
//	models.go    the structs that go in and out as JSON
//	store.go     every SQL query
//	handlers.go  the five HTTP endpoints
//	validate.go  input rules
//	seed.go      loads data/vehicles.json
//	schema.sql   the tables, embedded below
//
// Run the server with `go run ./app`, and load the fixtures with
// `go run ./app seed`. Both are run from the repository root, which is why
// SEED_FILE is relative to it.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "embed"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

// The schema is embedded so the binary carries it and `go run .` works from
// anywhere, with no separate migration step to remember.
//
// The line below is a compiler directive, not a comment. It tells Go to read
// schema.sql at build time and store its contents in this string variable, so
// the binary carries the schema inside it and there is no separate .sql file
// to ship or lose. Note there is no space after the slashes -- with one, it is
// just a comment and the embed silently does not happen.
//
//go:embed schema.sql
var schemaSQL string

func main() {
	// `go run ./app seed` loads the vehicle fixtures; anything else runs the server.
	if len(os.Args) > 1 && os.Args[1] == "seed" {
		if err := runSeed(); err != nil {
			log.Fatalf("seed: %v", err)
		}
		return
	}

	if err := runServer(); err != nil {
		log.Fatalf("server: %v", err)
	}
}

func runServer() error {
	// A context carries cancellation down a call chain. NotifyContext cancels
	// this one when you press Ctrl+C (SIGINT) or the OS asks the process to
	// quit (SIGTERM), which is how the graceful shutdown below is triggered.
	// `defer` schedules stop() to run when this function returns, no matter
	// which path it returns by -- Go's version of a finally block.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := connectDB(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()

	srv := &Server{store: &Store{pool: pool}}

	port := env("HTTP_PORT", "8080")
	httpServer := &http.Server{
		Addr:    ":" + port,
		Handler: logRequests(srv.routes()),
		// Explicit timeouts: the defaults are unlimited, which lets one slow
		// client hold a connection open forever.
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// ListenAndServe blocks forever, so it runs in a goroutine (a lightweight
	// thread) and reports failure back over a channel. Without this, the select
	// below could never also watch for the shutdown signal.
	errCh := make(chan error, 1)
	go func() {
		log.Printf("listening on http://localhost:%s", port)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	// select waits on several channels at once and proceeds with whichever is
	// ready first: either the server failed, or a shutdown signal arrived.
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		// Let in-flight requests finish instead of dropping them.
		log.Println("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	}
}

// routes maps paths to handlers.
//
// Go's standard router handles "POST /campaigns/{id}/vehicles" and
// r.PathValue("id") on its own, so no third-party router is needed. It is a
// method on Server rather than inline in runServer so the tests can exercise
// the real routing table instead of calling handlers directly.
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /vehicles", s.listVehicles)
	mux.HandleFunc("GET /campaigns", s.listCampaigns)
	mux.HandleFunc("POST /campaigns", s.createCampaign)
	mux.HandleFunc("GET /campaigns/{id}", s.getCampaign)
	mux.HandleFunc("PATCH /campaigns/{id}", s.updateCampaign)
	mux.HandleFunc("DELETE /campaigns/{id}", s.deleteCampaign)
	mux.HandleFunc("POST /campaigns/{id}/vehicles", s.addVehicleToCampaign)
	mux.HandleFunc("DELETE /campaigns/{id}/vehicles/{vin}", s.removeVehicleFromCampaign)
	mux.HandleFunc("GET /openapi.yaml", serveOpenAPISpec)
	mux.HandleFunc("GET /docs", serveDocsPage)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	return mux
}

// connectDB opens the pool, checks it works, and applies the schema.
func connectDB(ctx context.Context) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, databaseURL())
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database unreachable (is `docker compose up -d` running?): %w", err)
	}

	// schema.sql is idempotent, so this is safe on every boot.
	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		pool.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}

	return pool, nil
}

// databaseURL builds the Postgres connection string from the environment.
// DATABASE_URL wins if set (that is how CI supplies it); otherwise it is
// assembled from the same POSTGRES_* variables docker-compose.yml reads, so
// the password is written in only one place.
func databaseURL() string {
	_ = godotenv.Load() // no .env in production, and that is fine

	if url := strings.TrimSpace(os.Getenv("DATABASE_URL")); url != "" {
		return url
	}

	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s",
		env("POSTGRES_USER", "ota"),
		os.Getenv("POSTGRES_PASSWORD"),
		env("DB_HOST", "localhost"),
		env("POSTGRES_PORT", "5433"),
		env("POSTGRES_DB", "ota"),
		env("DB_SSLMODE", "disable"),
	)
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// logRequests prints one line per request and turns a panic into a 500 instead
// of a dead server.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic on %s %s: %v", r.Method, r.URL.Path, rec)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"internal server error"}`))
			}
		}()

		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}
