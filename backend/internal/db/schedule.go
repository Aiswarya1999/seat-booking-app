// Creates the daily show schedule for every theatre.
// Rules (from the requirements):
//   - Each theatre starts its first show at a fixed time every day.
//   - Shows alternate between the two movies (A, B, A, B ...).
//   - 15 minutes gap between shows.
//   - No show may end after the theatre's cutoff time.
// It runs every time the backend starts and is SAFE to repeat: shows that already exist are skipped, so nothing is duplicated.
package db

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	gapMinutes     = 15 // break between two shows
	daysAhead      = 7  // generate shows for today + the next 6 days
	maxShowsPerDay = 5  // at most 5 shows per theatre per day
)

// Movie order used for alternating. The numbers are positions in movieOrder.
const (
	doomsday  = 0
	dunePart3 = 1
)

var movieOrder = []string{"Doomsday", "Dune - Part 3"}

// scheduleRule describes one theatre's daily timetable.
// All times are "minutes after midnight" of the day the shows START.
// Cutoffs after midnight keep counting up: 00:35 next day = 24*60 + 35.
type scheduleRule struct {
	theatre      string
	firstMovie   int // doomsday or dunePart3
	startMinute  int // when the first show starts
	cutoffMinute int // the last show must END at or before this
}

var rules = []scheduleRule{
	{"PVR", doomsday, 7*60 + 35, 24*60 + 35},    // starts 07:35, cutoff 00:35
	{"Inox", dunePart3, 9 * 60, 26 * 60},        // starts 09:00, cutoff 02:00
	{"Cinepolis", doomsday, 8 * 60, 24*60 + 30}, // starts 08:00, cutoff 00:30
}

// movieInfo holds what we need to know about a movie from the database.
type movieInfo struct {
	id      int
	minutes int
}

// EnsureSchedule inserts all missing shows for the next daysAhead days.
// loc is the theatres' timezone, because "7:35 am" means local time.
func EnsureSchedule(ctx context.Context, pool *pgxpool.Pool, loc *time.Location) error {
	// 1. Load movies (title -> id and duration)
	movies := map[string]movieInfo{}
	mrows, err := pool.Query(ctx, `SELECT id, title, duration_minutes FROM movies`)
	if err != nil {
		return fmt.Errorf("load movies: %w", err)
	}
	for mrows.Next() {
		var title string
		var m movieInfo
		if err := mrows.Scan(&m.id, &title, &m.minutes); err != nil {
			mrows.Close()
			return err
		}
		movies[title] = m
	}
	mrows.Close()

	// 2. Load theatres (name -> id)
	theatres := map[string]int{}
	trows, err := pool.Query(ctx, `SELECT id, name FROM theatres`)
	if err != nil {
		return fmt.Errorf("load theatres: %w", err)
	}
	for trows.Next() {
		var id int
		var name string
		if err := trows.Scan(&id, &name); err != nil {
			trows.Close()
			return err
		}
		theatres[name] = id
	}
	trows.Close()

	// 3. Insert all shows in ONE transaction (all or nothing)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // does nothing if we already committed

	// "Midnight today" in the theatre's timezone
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	created := 0
	for _, rule := range rules {
		theatreID, ok := theatres[rule.theatre]
		if !ok {
			return fmt.Errorf("theatre %q not found in database", rule.theatre)
		}

		for day := 0; day < daysAhead; day++ {
			dayStart := today.AddDate(0, 0, day)
			minute := rule.startMinute // the clock for this theatre and day
			idx := rule.firstMovie     // which movie plays next

			// Keep adding shows until the next one would end after the cutoff one would end after the cutoff (whichever comes first)
			for shown := 0; shown < maxShowsPerDay; shown++ {
				m, ok := movies[movieOrder[idx]]
				if !ok {
					return fmt.Errorf("movie %q not found in database", movieOrder[idx])
				}

				end := minute + m.minutes
				if end > rule.cutoffMinute {
					break // this show would finish too late; stop for the day
				}

				startsAt := dayStart.Add(time.Duration(minute) * time.Minute)
				endsAt := dayStart.Add(time.Duration(end) * time.Minute)

				// ON CONFLICT DO NOTHING: if this show already exists, skip it.
				tag, err := tx.Exec(ctx, `
					INSERT INTO shows (theatre_id, movie_id, starts_at, ends_at)
					VALUES ($1, $2, $3, $4)
					ON CONFLICT (theatre_id, starts_at) DO NOTHING`,
					theatreID, m.id, startsAt, endsAt)
				if err != nil {
					return fmt.Errorf("insert show: %w", err)
				}
				created += int(tag.RowsAffected())

				minute = end + gapMinutes         // next show starts after the gap
				idx = (idx + 1) % len(movieOrder) // alternate: A -> B -> A ...
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}
	log.Printf("schedule ready (%d new shows added)", created)
	return nil
}