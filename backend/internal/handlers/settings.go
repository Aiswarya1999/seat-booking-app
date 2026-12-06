// settings.go: reads the app settings from the admin_master table
// and serves them to the frontend as GET /api/config.
package handlers

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// rowQuerier is anything that can run QueryRow: both the connection pool and a
// transaction qualify, so loadSettings works in either place.
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// settings holds the values we use from the single admin_master row.
type settings struct {
	MinSeats         int
	MaxSeats         int
	ShowMaxDaysAhead int
	PollSeconds      int
	HoldMinutes      int // how long checkout seats are held
	MaxCartSeats     int // most seats in one checkout
}

func loadSettings(ctx context.Context, q rowQuerier) (settings, error) {
	var s settings
	err := q.QueryRow(ctx, `
		SELECT min_seats_per_booking, max_seats_per_booking,
		       show_max_days_ahead, seat_poll_seconds,
		       hold_minutes, max_cart_seats
		FROM admin_master WHERE id = 1`).
		Scan(&s.MinSeats, &s.MaxSeats, &s.ShowMaxDaysAhead, &s.PollSeconds,
			&s.HoldMinutes, &s.MaxCartSeats)
	return s, err
}

// GET /api/config: the settings the browser needs (public, no secrets).
func (a *API) GetConfig(w http.ResponseWriter, r *http.Request) {
	s, err := loadSettings(r.Context(), a.Pool)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{
		"minSeats":     s.MinSeats,
		"maxSeats":     s.MaxSeats,
		"pollSeconds":  s.PollSeconds,
		"holdMinutes":  s.HoldMinutes,
		"maxCartSeats": s.MaxCartSeats,
	})
}