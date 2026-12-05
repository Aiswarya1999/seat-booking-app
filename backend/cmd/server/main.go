// main.go: entry point of the backend.
// For now it only does 3 things:
//   1. Reads settings from environment variables
//   2. Connects to PostgreSQL (retrying until the DB is ready)
//   3. Serves a /health endpoint so we can test everything works
package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// getEnv returns the environment variable's value, or a default value if the variable is not set.
func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// connectDB tries to connect to PostgreSQL up to 10 times.
// Even with the Docker healthcheck, retrying makes the backend robust if the DB is slow to start.
func connectDB(ctx context.Context, url string) (*pgxpool.Pool, error) {
	var lastErr error
	for attempt := 1; attempt <= 10; attempt++ {
		// A "pool" keeps several DB connections open and reuses them
		pool, err := pgxpool.New(ctx, url)
		if err == nil {
			// Ping checks the DB is really reachable
			if err = pool.Ping(ctx); err == nil {
				log.Println("connected to database")
				return pool, nil
			}
			pool.Close()
		}
		lastErr = err
		log.Printf("database not ready (attempt %d/10): %v", attempt, err)
		time.Sleep(2 * time.Second) // wait 2 seconds, then try again
	}
	return nil, lastErr
}

// corsMiddleware lets the frontend (port 5173) call the backend (port 8080).
// Browsers block calls between different ports unless the server allows it.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		// Browsers send an OPTIONS "preflight" request first; answer it and stop
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	// 1. Read settings (defaults work if nothing is set)
	port := getEnv("PORT", "8080")
	dbURL := getEnv("DATABASE_URL", "postgres://theatre:theatre_pass@localhost:5432/theatre?sslmode=disable")

	// 2. Connect to the database
	ctx := context.Background()
	pool, err := connectDB(ctx, dbURL)
	if err != nil {
		log.Fatalf("could not connect to database: %v", err)
	}
	defer pool.Close() // close connections when the program exits

	// 3. Set up the router and routes
	r := chi.NewRouter()
	r.Use(corsMiddleware)

	// GET /health: checks the server AND the database
	r.Get("/health", func(w http.ResponseWriter, req *http.Request) {
		// Give the DB check at most 2 seconds
		c, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()

		w.Header().Set("Content-Type", "application/json")
		if err := pool.Ping(c); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable) // 503
			json.NewEncoder(w).Encode(map[string]string{"status": "db down"})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	// 4. Start the server
	log.Printf("backend listening on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, r))
}