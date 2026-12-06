// admin.go: admin endpoints for SHOWS (all behind the admin token, see adminauth.go).
//   GET    /api/movies             -> list active movies (public, used by the admin dropdown too)
//   POST   /api/admin/shows        -> create a show
//   DELETE /api/admin/shows/{id}   -> delete a show (only when safe)
//
// OVERLAP PROTECTION has two layers, like the double-booking protection:
//   1. A check in this code, which gives a friendly message.
//   2. The database exclusion constraint no_overlapping_shows (final guarantee,
//      works even if two admins submit at the same instant).
package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---------- GET /api/movies ----------

type movieOut struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	DurationMin int    `json:"durationMinutes"`
}

func (a *API) ListMovies(w http.ResponseWriter, r *http.Request) {
	// Only ACTIVE movies are shown in the app
	rows, err := a.Pool.Query(r.Context(),
		`SELECT id, title, duration_minutes FROM movie_master WHERE is_active ORDER BY id`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()

	out := []movieOut{}
	for rows.Next() {
		var m movieOut
		if err := rows.Scan(&m.ID, &m.Title, &m.DurationMin); err != nil {
			serverError(w, err)
			return
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- POST /api/admin/shows ----------

type createShowReq struct {
	TheatreID int    `json:"theatreId"`
	MovieID   int    `json:"movieId"`
	Date      string `json:"date"` // e.g. "2026-12-10"
	Time      string `json:"time"` // e.g. "19:30" (theatre local time, 24-hour)
}

type createdShow struct {
	ID        int       `json:"id"`
	TheatreID int       `json:"theatreId"`
	Theatre   string    `json:"theatre"`
	MovieID   int       `json:"movieId"`
	Movie     string    `json:"movie"`
	StartsAt  time.Time `json:"startsAt"`
	EndsAt    time.Time `json:"endsAt"`
}

func (a *API) CreateShow(w http.ResponseWriter, r *http.Request) {
	var in createShowReq
	if !decodeJSON(w, r, &in) {
		return
	}

	// ---- 1. Validate the input ----
	if in.TheatreID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_theatre", "Please choose a theatre")
		return
	}
	if in.MovieID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_movie", "Please choose a movie")
		return
	}
	// Combine date + time and read them as LOCAL time in the theatres' timezone.
	startsAt, err := time.ParseInLocation("2006-01-02 15:04",
		strings.TrimSpace(in.Date)+" "+strings.TrimSpace(in.Time), a.Loc)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_datetime",
			"Date must look like 2026-12-10 and time like 19:30")
		return
	}

	ctx := r.Context()

	// How far ahead may a show be scheduled? (a setting in admin_master)
	cfg, err := loadSettings(ctx, a.Pool)
	if err != nil {
		serverError(w, err)
		return
	}

	// ---- 2. Do the theatre and the movie exist (and are they active)? ----
	// We also read this theatre's own minimum gap between shows.
	var theatreName string
	var gapMinutes int
	err = a.Pool.QueryRow(ctx,
		`SELECT name, gap_minutes FROM theatre_master WHERE id = $1 AND is_active`,
		in.TheatreID).Scan(&theatreName, &gapMinutes)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "theatre_not_found", "Theatre not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}

	var movieTitle string
	var duration int
	err = a.Pool.QueryRow(ctx,
		`SELECT title, duration_minutes FROM movie_master WHERE id = $1 AND is_active`,
		in.MovieID).Scan(&movieTitle, &duration)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "movie_not_found", "Movie not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}

	// The end time comes from the movie's length, so the admin never types it.
	endsAt := startsAt.Add(time.Duration(duration) * time.Minute)

	// ---- 3. Not in the past, not too far ahead. The DATABASE clock decides. ----
	var inFuture, tooFar bool
	err = a.Pool.QueryRow(ctx, `
		SELECT $1::timestamptz > now(),
		       $1::timestamptz > now() + $2::int * interval '1 day'`,
		startsAt, cfg.ShowMaxDaysAhead).Scan(&inFuture, &tooFar)
	if err != nil {
		serverError(w, err)
		return
	}
	if !inFuture {
		writeError(w, http.StatusBadRequest, "show_in_past", "A show cannot start in the past")
		return
	}
	if tooFar {
		writeError(w, http.StatusBadRequest, "date_too_far",
			fmt.Sprintf("Shows can be scheduled at most %d days ahead", cfg.ShowMaxDaysAhead))
		return
	}

	// ---- 4. Overlap check (friendly layer). Is there any show in this theatre
	//         that overlaps, or sits closer than the theatre's minimum gap? ----
	var cTitle string
	var cStart, cEnd time.Time
	err = a.Pool.QueryRow(ctx, `
		SELECT m.title, sh.starts_at, sh.ends_at
		FROM shows sh
		JOIN movie_master m ON m.id = sh.movie_id
		WHERE sh.theatre_id = $1
		  AND sh.starts_at < $3::timestamptz + $4::int * interval '1 minute'
		  AND sh.ends_at   > $2::timestamptz - $4::int * interval '1 minute'
		ORDER BY sh.starts_at
		LIMIT 1`,
		in.TheatreID, startsAt, endsAt, gapMinutes).Scan(&cTitle, &cStart, &cEnd)
	if err == nil {
		// A clashing show was found
		writeError(w, http.StatusConflict, "show_overlap", fmt.Sprintf(
			"This clashes with %s (%s to %s). Shows in the same theatre need at least %d minutes between them.",
			cTitle,
			cStart.In(a.Loc).Format("Mon 2 Jan, 15:04"),
			cEnd.In(a.Loc).Format("15:04"),
			gapMinutes))
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) { // ErrNoRows means "no clash", which is good
		serverError(w, err)
		return
	}

	// ---- 5. Insert. The database exclusion constraint is the FINAL safety net:
	//         if another admin created a clashing show a moment ago, it fails here. ----
	var id int
	err = a.Pool.QueryRow(ctx, `
		INSERT INTO shows (theatre_id, movie_id, starts_at, ends_at)
		VALUES ($1, $2, $3, $4) RETURNING id`,
		in.TheatreID, in.MovieID, startsAt, endsAt).Scan(&id)
	if hasPgCode(err, "23P01") || hasPgCode(err, "23505") { // exclusion / unique violation
		writeError(w, http.StatusConflict, "show_overlap",
			"Another show was just added at that time. Please choose a different time.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, createdShow{
		ID: id, TheatreID: in.TheatreID, Theatre: theatreName,
		MovieID: in.MovieID, Movie: movieTitle,
		StartsAt: startsAt.In(a.Loc), EndsAt: endsAt.In(a.Loc),
	})
}

// ---------- DELETE /api/admin/shows/{id} ----------

func (a *API) DeleteShow(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "Show id must be a positive number")
		return
	}

	ctx := r.Context()
	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)

	// Lock the show row. A booking being made at this moment must finish first
	// (so we count it), and a booking that comes later has to wait for us.
	var started bool
	err = tx.QueryRow(ctx,
		`SELECT starts_at <= now() FROM shows WHERE id = $1 FOR UPDATE`, id).Scan(&started)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "show_not_found", "Show not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if started {
		writeError(w, http.StatusConflict, "show_started",
			"A show that has already started cannot be deleted")
		return
	}

	// Never silently destroy customers' bookings: refuse if any are still live
	// (a live booking is one whose status has the BOOKED role).
	var active int
	err = tx.QueryRow(ctx, `
		SELECT count(*)
		FROM bookings b
		JOIN status_master st ON st.code = b.status
		WHERE b.show_id = $1 AND st.role = 'BOOKED'`, id).Scan(&active)
	if err != nil {
		serverError(w, err)
		return
	}
	if active > 0 {
		writeError(w, http.StatusConflict, "show_has_bookings", fmt.Sprintf(
			"This show has %d confirmed booking(s). Cancel them first, then delete the show.", active))
		return
	}

	// Only cancelled bookings (if any) remain; they are removed with the show.
	if _, err := tx.Exec(ctx, `DELETE FROM shows WHERE id = $1`, id); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": id})
}