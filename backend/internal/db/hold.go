// holds.go: housekeeping for seat holds.
package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ReleaseExpiredHolds deletes every hold whose time is up and returns how many it removed.
// Expired holds are ALREADY ignored everywhere (all queries filter expires_at > now()),
// so this job only keeps the table small. SKIP LOCKED means it never waits for, or
// deadlocks with, a customer who is changing a hold at the same moment.
func ReleaseExpiredHolds(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	tag, err := pool.Exec(ctx, `
		DELETE FROM seat_holds
		WHERE id IN (
			SELECT id FROM seat_holds
			WHERE expires_at <= now()
			ORDER BY id
			FOR UPDATE SKIP LOCKED
		)`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}