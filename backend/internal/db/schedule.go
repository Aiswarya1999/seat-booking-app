// schedule.go: creates the daily show schedule for every ACTIVE theatre.
//
// Everything comes from the database:
//   - admin_master:   how many days ahead to create shows (schedule_days_ahead)
//   - theatre_master: first show time, cutoff, shows per day, gap, which movie starts
//   - movie_master:   the active movies and their durations
//
// Rules:
//   - Each theatre starts its first show at first_show_time every day.
//   - Shows rotate through the active movies (A, B, A, B ... or A, B, C, A ...).
//   - gap_minutes between shows.
//   - At most shows_per_day shows per theatre per day.
//   - No show may end after the theatre's cutoff (a safety limit).
//
// It is SAFE to run again and again: shows that already exist are skipped.
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type movieRow struct {
	id      int
	minutes int
}

// theatreRow holds one theatre's timetable. Times are "minutes after midnight";
// a cutoff after midnight keeps counting up (00:35 next day = 24*60 + 35).
type theatreRow struct {
	id           int
	name         string
	startMinute  int
	cutoffMinute int
	showsPerDay  int
	gapMinutes   int
	movieOffset  int
}

// EnsureSchedule inserts all missing shows for the coming days.
// loc is the theatres' timezone, because "7:35 am" means local time.
// It returns how many NEW shows were added.
func EnsureSchedule(ctx context.Context, pool *pgxpool.Pool, loc *time.Location) (int, error) {
	// 0. How many days ahead? (a setting in admin_master)
	var daysAhead int
	if err := pool.QueryRow(ctx,
		`SELECT schedule_days_ahead FROM admin_master WHERE id = 1`).Scan(&daysAhead); err != nil {
		return 0, fmt.Errorf("load settings: %w", err)
	}

	// 1. Active movies, in a stable order (by id). The rotation uses this order.
	mrows, err := pool.Query(ctx,
		`SELECT id, duration_minutes FROM movie_master WHERE is_active ORDER BY id`)
	if err != nil {
		return 0, fmt.Errorf("load movies: %w", err)
	}
	var movies []movieRow
	for mrows.Next() {
		var m movieRow
		if err := mrows.Scan(&m.id, &m.minutes); err != nil {
			mrows.Close()
			return 0, err
		}
		movies = append(movies, m)
	}
	mrows.Close()

	// 2. Active theatres with their timetable.
	// EXTRACT(EPOCH FROM time) = seconds since midnight, so /60 = minutes since midnight.
	trows, err := pool.Query(ctx, `
		SELECT id, name,
		       (EXTRACT(EPOCH FROM first_show_time) / 60)::int,
		       (EXTRACT(EPOCH FROM cutoff_time) / 60)::int
		           + CASE WHEN cutoff_next_day THEN 1440 ELSE 0 END,
		       shows_per_day, gap_minutes, start_movie_offset
		FROM theatre_master
		WHERE is_active
		ORDER BY id`)
	if err != nil {
		return 0, fmt.Errorf("load theatres: %w", err)
	}
	var theatres []theatreRow
	for trows.Next() {
		var t theatreRow
		if err := trows.Scan(&t.id, &t.name, &t.startMinute, &t.cutoffMinute,
			&t.showsPerDay, &t.gapMinutes, &t.movieOffset); err != nil {
			trows.Close()
			return 0, err
		}
		theatres = append(theatres, t)
	}
	trows.Close()

	// Nothing to schedule (no active movies or theatres): that is not an error.
	if len(movies) == 0 || len(theatres) == 0 {
		return 0, nil
	}

	// 3. Insert all shows in ONE transaction (all or nothing)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) // does nothing if we already committed

	// "Midnight today" in the theatres' timezone
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	created := 0
	for _, t := range theatres {
		for day := 0; day < daysAhead; day++ {
			dayStart := today.AddDate(0, 0, day)
			minute := t.startMinute // the clock for this theatre and day

			for k := 0; k < t.showsPerDay; k++ {
				// Rotate through the active movies, starting at this theatre's offset
				m := movies[(t.movieOffset+k)%len(movies)]

				end := minute + m.minutes
				if end > t.cutoffMinute {
					break // this show would finish too late; stop for the day
				}

				startsAt := dayStart.Add(time.Duration(minute) * time.Minute)
				endsAt := dayStart.Add(time.Duration(end) * time.Minute)

				// ON CONFLICT DO NOTHING (no target): skips a show that already exists AND
				// one that would overlap another show (for example one an admin added).
				tag, err := tx.Exec(ctx, `
					INSERT INTO shows (theatre_id, movie_id, starts_at, ends_at)
					VALUES ($1, $2, $3, $4)
					ON CONFLICT DO NOTHING`,
					t.id, m.id, startsAt, endsAt)
				if err != nil {
					return 0, fmt.Errorf("insert show: %w", err)
				}
				created += int(tag.RowsAffected())

				minute = end + t.gapMinutes // next show starts after the gap
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return created, nil
}