// handlers.go: the read-only API endpoints.
// Each handler: read input -> validate -> query the database -> send JSON.
package handlers

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// API holds what every handler needs: the database pool and the timezone.
type API struct {
	Pool *pgxpool.Pool
	Loc  *time.Location // theatres' timezone, used to define "a day"
}

// GET /api/theatres

type theatreOut struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Seats int    `json:"seats"`
}

func (a *API) ListTheatres(w http.ResponseWriter, r *http.Request) {
	// LEFT JOIN + count gives the number of seats in each theatre
	rows, err := a.Pool.Query(r.Context(), `
		SELECT t.id, t.name, count(s.id)
		FROM theatres t
		LEFT JOIN seats s ON s.theatre_id = t.id
		GROUP BY t.id, t.name
		ORDER BY t.id`)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()

	out := []theatreOut{} // empty list (not null) when there is no data
	for rows.Next() {
		var t theatreOut
		if err := rows.Scan(&t.ID, &t.Name, &t.Seats); err != nil {
			serverError(w, err)
			return
		}
		out = append(out, t)
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /api/theatres/{id}/shows?date=YYYY-MM-DD

type showSummary struct {
	ID             int       `json:"id"`
	Movie          string    `json:"movie"`
	DurationMin    int       `json:"durationMinutes"`
	StartsAt       time.Time `json:"startsAt"`
	EndsAt         time.Time `json:"endsAt"`
	Started        bool      `json:"started"` // true = booking is closed
	TotalSeats     int       `json:"totalSeats"`
	AvailableSeats int       `json:"availableSeats"`
}

func (a *API) ListShows(w http.ResponseWriter, r *http.Request) {
	theatreID, ok := parseID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "Theatre id must be a positive number")
		return
	}

	// Which day? Default is today (in the theatres' timezone).
	day := time.Now().In(a.Loc)
	if q := r.URL.Query().Get("date"); q != "" {
		parsed, err := time.ParseInLocation("2006-01-02", q, a.Loc)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_date", "Date must look like 2026-12-06")
			return
		}
		day = parsed
	}
	// The day runs from midnight to the next midnight, in local time
	dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, a.Loc)
	dayEnd := dayStart.AddDate(0, 0, 1)

	// 404 if the theatre does not exist (instead of an empty list)
	var exists bool
	err := a.Pool.QueryRow(r.Context(),
		`SELECT EXISTS (SELECT 1 FROM theatres WHERE id = $1)`, theatreID).Scan(&exists)
	if err != nil {
		serverError(w, err)
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, "theatre_not_found", "Theatre not found")
		return
	}

	// "started" uses the DATABASE clock (now()), not the client's clock.
	// The two sub-selects count total seats and currently booked seats.
	rows, err := a.Pool.Query(r.Context(), `
		SELECT sh.id, m.title, m.duration_minutes, sh.starts_at, sh.ends_at,
		       sh.starts_at <= now() AS started,
		       (SELECT count(*) FROM seats se WHERE se.theatre_id = sh.theatre_id),
		       (SELECT count(*) FROM booking_seats bs
		         WHERE bs.show_id = sh.id AND bs.active)
		FROM shows sh
		JOIN movies m ON m.id = sh.movie_id
		WHERE sh.theatre_id = $1 AND sh.starts_at >= $2 AND sh.starts_at < $3
		ORDER BY sh.starts_at`,
		theatreID, dayStart, dayEnd)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()

	out := []showSummary{}
	for rows.Next() {
		var s showSummary
		var booked int
		if err := rows.Scan(&s.ID, &s.Movie, &s.DurationMin, &s.StartsAt, &s.EndsAt,
			&s.Started, &s.TotalSeats, &booked); err != nil {
			serverError(w, err)
			return
		}
		s.AvailableSeats = s.TotalSeats - booked
		s.StartsAt = s.StartsAt.In(a.Loc) // show times in local time
		s.EndsAt = s.EndsAt.In(a.Loc)
		out = append(out, s)
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /api/shows/{id}/seats

type showDetail struct {
	ID       int       `json:"id"`
	Theatre  string    `json:"theatre"`
	Movie    string    `json:"movie"`
	StartsAt time.Time `json:"startsAt"`
	EndsAt   time.Time `json:"endsAt"`
	Started  bool      `json:"started"`
}

type seatOut struct {
	ID      int    `json:"id"`
	Label   string `json:"label"`   // e.g. "A5"
	Row     string `json:"row"`     // e.g. "A"
	Number  int    `json:"number"`  // e.g. 5
	Col     int    `json:"col"`     // visual column (gaps = aisles)
	Section string `json:"section"` // e.g. "Stalls"
	Booked  bool   `json:"booked"`
}

type seatMapOut struct {
	Show  showDetail `json:"show"`
	Seats []seatOut  `json:"seats"`
}

func (a *API) SeatMap(w http.ResponseWriter, r *http.Request) {
	showID, ok := parseID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "Show id must be a positive number")
		return
	}

	// 1. The show itself. pgx.ErrNoRows means "no such show" -> 404.
	var show showDetail
	var theatreID int
	err := a.Pool.QueryRow(r.Context(), `
		SELECT sh.id, sh.theatre_id, t.name, m.title, sh.starts_at, sh.ends_at,
		       sh.starts_at <= now()
		FROM shows sh
		JOIN theatres t ON t.id = sh.theatre_id
		JOIN movies   m ON m.id = sh.movie_id
		WHERE sh.id = $1`, showID).
		Scan(&show.ID, &theatreID, &show.Theatre, &show.Movie,
			&show.StartsAt, &show.EndsAt, &show.Started)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "show_not_found", "Show not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	show.StartsAt = show.StartsAt.In(a.Loc)
	show.EndsAt = show.EndsAt.In(a.Loc)

	// 2. Every seat of the theatre. LEFT JOIN finds an ACTIVE booking for this
	//    show: if one exists the seat is booked, otherwise it is free.
	rows, err := a.Pool.Query(r.Context(), `
		SELECT s.id, s.row_label, s.seat_number, s.grid_col, s.section,
		       (bs.id IS NOT NULL) AS booked
		FROM seats s
		LEFT JOIN booking_seats bs
		       ON bs.seat_id = s.id AND bs.show_id = $1 AND bs.active
		WHERE s.theatre_id = $2
		ORDER BY s.row_label, s.grid_col`, showID, theatreID)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()

	seats := []seatOut{}
	for rows.Next() {
		var s seatOut
		if err := rows.Scan(&s.ID, &s.Row, &s.Number, &s.Col, &s.Section, &s.Booked); err != nil {
			serverError(w, err)
			return
		}
		s.Label = s.Row + strconv.Itoa(s.Number)
		seats = append(seats, s)
	}
	writeJSON(w, http.StatusOK, seatMapOut{Show: show, Seats: seats})
}

// serverError logs the REAL error (for us) and sends a safe, generic
// message to the client, so users never see raw database errors.
func serverError(w http.ResponseWriter, err error) {
	log.Printf("internal error: %v", err)
	writeError(w, http.StatusInternalServerError, "internal_error", "Something went wrong. Please try again.")
}