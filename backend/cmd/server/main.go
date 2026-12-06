// main.go: entry point of the backend.
// It does these things:
//   1. Reads settings from environment variables
//   2. Connects to PostgreSQL (retrying until the DB is ready)
//   3. Creates the tables and seed data (migrations)
//   4. Creates the show schedule, and re-checks it every minute
//   5. Registers the API routes and starts the server
package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"
	"time"
	_ "time/tzdata" // embeds timezone data, because the tiny Alpine image has none

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"theatre-booking/internal/db"
	"theatre-booking/internal/handlers"
)

// How often the backend looks at theatre_master and movie_master for changes
// and creates any missing shows.
const scheduleRefresh = time.Minute
// How often expired seat holds are deleted from the table
// (they are already ignored the moment they expire; this only keeps the table small).
const holdCleanup = 30 * time.Second
// getEnv returns the environment variable's value,
// or a default value if the variable is not set.
func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// connectDB tries to connect to PostgreSQL up to 10 times.
// Why: even with the Docker healthcheck, retrying makes the backend
// robust if the DB is slow to start (the assignment asks for this).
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
// X-Admin-Token must be allowed because the admin calls send it.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Admin-Token")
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

	// 3. Create tables and seed data (only runs what hasn't run before)
	if err := db.Migrate(ctx, pool); err != nil {
		log.Fatalf("migration failed: %v", err)
	}

	// 4. Show times like "7:35 am" are LOCAL times, so we need the theatres' timezone
	tz := getEnv("THEATRE_TZ", "Asia/Kolkata")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		log.Fatalf("invalid timezone %q: %v", tz, err)
	}

	// runSchedule creates any missing shows. The mutex makes sure two runs
	// (the timer and an admin action) never happen at the same time.
	var scheduleMu sync.Mutex
	runSchedule := func() (int, error) {
		scheduleMu.Lock()
		defer scheduleMu.Unlock()
		return db.EnsureSchedule(ctx, pool, loc)
	}

	// Create the show schedule now (safe to run on every start)
	added, err := runSchedule()
	if err != nil {
		log.Fatalf("schedule failed: %v", err)
	}
	log.Printf("schedule ready (%d new shows added)", added)

	// Then keep checking in the background. When someone adds a theatre or movie
	// with SQL, its shows appear within a minute, with no restart.
	go func() {
		ticker := time.NewTicker(scheduleRefresh)
		defer ticker.Stop()
		for range ticker.C {
			n, err := runSchedule()
			if err != nil {
				log.Printf("schedule refresh failed: %v", err)
				continue
			}
			if n > 0 { // only log when something actually changed
				log.Printf("schedule refresh: %d new shows added", n)
			}
		}
	}()
	// Release expired seat holds in the background.
	go func() {
		ticker := time.NewTicker(holdCleanup)
		defer ticker.Stop()
		for range ticker.C {
			n, err := db.ReleaseExpiredHolds(ctx, pool)
			if err != nil {
				log.Printf("hold cleanup failed: %v", err)
				continue
			}
			if n > 0 { // only log when something was released
				log.Printf("released %d expired seat holds", n)
			}
		}
	}()
	// 5. Set up the router and routes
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

	// The API routes. Every route is under /api.
	api := &handlers.API{
		Pool: pool,
		Loc:  loc,
		// Used by the admin handlers after adding a theatre or movie
		RefreshSchedule: func() {
			n, err := runSchedule()
			if err != nil {
				log.Printf("schedule refresh failed: %v", err)
			} else if n > 0 {
				log.Printf("schedule refresh (admin action): %d new shows added", n)
			}
		},
	}
	r.Route("/api", func(r chi.Router) {
		// Read side (public)
		r.Get("/config", api.GetConfig)
		r.Get("/theatres", api.ListTheatres)
		r.Get("/theatres/{id}/shows", api.ListShows)
		r.Get("/shows/{id}/seats", api.SeatMap)
		r.Get("/movies", api.ListMovies)

		// Booking engine (public)
		r.Post("/bookings", api.CreateBooking)
		r.Get("/bookings", api.ListBookings)
		r.Post("/bookings/{id}/cancel", api.CancelBooking)
		
		// Checkout cart with seat holds (public: a customer is identified by a random session id)
		r.Get("/cart", api.GetCart)
		r.Delete("/cart", api.ClearCart)
		r.Put("/cart/show", api.SetCartShow)
		r.Post("/cart/checkout", api.CheckoutCart)

		// Admin
		r.Route("/admin", func(r chi.Router) {
			r.Post("/login", api.AdminLogin) // the only open admin route

			// Everything below needs the token returned by /login
			r.Group(func(r chi.Router) {
				r.Use(api.RequireAdmin)
				r.Post("/shows", api.CreateShow)
				r.Delete("/shows/{id}", api.DeleteShow)
				r.Post("/movies", api.CreateMovie)
				r.Post("/theatres", api.CreateTheatre)
			})
		})
	})

	// 6. Start the server
	log.Printf("backend listening on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, r))
}