// migrate.go: a tiny migration runner.
// It runs every .sql file in the migrations folder, in filename order, and remembers which ones already ran (in a table called schema_migrations).
// Result: the database is set up automatically, and restarting is safe.
package db

import (
	"context"
	"embed"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"
)

// This line copies the .sql files INTO the compiled Go program, so the Docker image needs no extra files.
//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrate applies all migrations that have not been applied yet.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	// 1. A table that records which migration files already ran
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`)
	if err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	// 2. Read all migration files. ReadDir returns them sorted by name, which is why we name them 001_..., 002_...
	files, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}

	for _, f := range files {
		version := f.Name()

		// 3. Skip files that already ran
		var already bool
		err := pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`,
			version).Scan(&already)
		if err != nil {
			return fmt.Errorf("check %s: %w", version, err)
		}
		if already {
			continue
		}

		// 4. Run the file inside ONE transaction: either the whole file applies, or nothing does (no half-built database).
		sqlBytes, err := migrationFiles.ReadFile("migrations/" + version)
		if err != nil {
			return fmt.Errorf("read %s: %w", version, err)
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			tx.Rollback(ctx) // undo everything from this file
			return fmt.Errorf("apply %s: %w", version, err)
		}
		// Record that this file has run
		if _, err := tx.Exec(ctx,
			`INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("record %s: %w", version, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		log.Printf("applied migration %s", version)
	}
	return nil
}