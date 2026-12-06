// handlers.go: the read-only API endpoints.
// Each handler: read input -> validate -> query the database -> send JSON.
package handlers

import (
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// API holds what every handler needs.
type API struct {
	Pool *pgxpool.Pool
	Loc  *time.Location // theatres' timezone, used to define "a day"

	// Set by main.go: creates any missing shows right now (after an admin adds a theatre or movie)
	RefreshSchedule func()

	// Admin login tokens (see adminauth.go). mu protects the map.
	mu     sync.Mutex
	tokens map[string]time.Time
}

// ---------- GET /api/theatres ----------

type theatreOut struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Seats int    `json:"seats"`
}

func (a *API) ListTheatres(w http.ResponseWriter, r *http.Request) {
	// Only ACTIVE theatres. LEFT JOIN + count gives the number of seats in each.
	rows, err := a.Pool.Query(r.Context(), `
		SELECT t.id, t.name, count(s.id)
		FROM theatre_master t
		LEFT JOIN seat_master s ON s.theatre_id = t.id
		WHERE t.is_active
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

// ---------- GET /api/theatres/{id}/shows?date=YYYY-MM-DD ----------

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

	// 404 if the theatre does not exist or is switched off (instead of an empty list)
	var exists bool
	err := a.Pool.QueryRow(r.Context(),
		`SELECT EXISTS (SELECT 1 FROM theatre_master WHERE id = $1 AND is_active)`,
		theatreID).Scan(&exists)
	if err != nil {
		serverError(w, err)
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, "theatre_not_found", "Theatre not found")
		return
	}

	// "started" uses the DATABASE clock (now()), not the client's clock.
	// Unavailable seats = booked seats + seats currently HELD in someone's checkout.
	// Shows of an inactive (removed) movie are hidden.
	rows, err := a.Pool.Query(r.Context(), `
		SELECT sh.id, m.title, m.duration_minutes, sh.starts_at, sh.ends_at,
		       sh.starts_at <= now() AS started,
		       (SELECT count(*) FROM seat_master se WHERE se.theatre_id = sh.theatre_id),
		       (SELECT count(*) FROM booking_seats bs
		         WHERE bs.show_id = sh.id AND bs.active)
		     + (SELECT count(*) FROM seat_holds h
		         WHERE h.show_id = sh.id AND h.expires_at > now())
		FROM shows sh
		JOIN movie_master m ON m.id = sh.movie_id
		WHERE sh.theatre_id = $1 AND sh.starts_at >= $2 AND sh.starts_at < $3
		  AND m.is_active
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
		var unavailable int
		if err := rows.Scan(&s.ID, &s.Movie, &s.DurationMin, &s.StartsAt, &s.EndsAt,
			&s.Started, &s.TotalSeats, &unavailable); err != nil {
			serverError(w, err)
			return
		}
		s.AvailableSeats = s.TotalSeats - unavailable
		s.StartsAt = s.StartsAt.In(a.Loc) // show times in local time
		s.EndsAt = s.EndsAt.In(a.Loc)
		out = append(out, s)
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- GET /api/shows/{id}/seats?session=ID ----------

type showDetail struct {
	ID        int       `json:"id"`
	TheatreID int       `json:"theatreId"` // lets the browser compare with the checkout's theatre
	Theatre   string    `json:"theatre"`
	Movie     string    `json:"movie"`
	StartsAt  time.Time `json:"startsAt"`
	EndsAt    time.Time `json:"endsAt"`
	Started   bool      `json:"started"`
}

type seatOut struct {
	ID      int    `json:"id"`
	Label   string `json:"label"`   // the seat name from seat_master, e.g. "A5"
	Row     string `json:"row"`     // e.g. "A"
	Number  int    `json:"number"`  // e.g. 5
	Col     int    `json:"col"`     // visual column (gaps = aisles)
	Section string `json:"section"` // e.g. "Stalls"
	Booked  bool   `json:"booked"`  // already bought
	Held    bool   `json:"held"`    // held in ANOTHER customer's checkout (for a few minutes)
	Mine    bool   `json:"mine"`    // held in THIS customer's own checkout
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

	// The customer's session id (optional). It lets us tell "held by me" from "held by others".
	session := r.URL.Query().Get("session")
	if !sessionRe.MatchString(session) {
		session = ""
	}

	// 1. The show itself. pgx.ErrNoRows means "no such show" -> 404.
	// (No is_active filter here: people who already booked must still see their show.)
	var show showDetail
	var theatreID int
	err := a.Pool.QueryRow(r.Context(), `
		SELECT sh.id, sh.theatre_id, t.name, m.title, sh.starts_at, sh.ends_at,
		       sh.starts_at <= now()
		FROM shows sh
		JOIN theatre_master t ON t.id = sh.theatre_id
		JOIN movie_master   m ON m.id = sh.movie_id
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
	show.TheatreID = theatreID
	show.StartsAt = show.StartsAt.In(a.Loc)
	show.EndsAt = show.EndsAt.In(a.Loc)

	// 2. Every seat of the theatre, with its name taken from seat_master.
	//    - a LEFT JOIN on ACTIVE bookings tells us which seats are booked
	//    - a LEFT JOIN on UNEXPIRED holds tells us which seats are held (by me or by others)
	rows, err := a.Pool.Query(r.Context(), `
		SELECT s.id, s.seat_name, s.row_label, s.seat_number, s.grid_col, s.section,
		       (bs.id IS NOT NULL)                           AS booked,
		       (h.id IS NOT NULL AND h.session_id <> $3::text) AS held,
		       (h.id IS NOT NULL AND h.session_id =  $3::text) AS mine
		FROM seat_master s
		LEFT JOIN booking_seats bs
		       ON bs.seat_id = s.id AND bs.show_id = $1 AND bs.active
		LEFT JOIN seat_holds h
		       ON h.seat_id = s.id AND h.show_id = $1 AND h.expires_at > now()
		WHERE s.theatre_id = $2
		ORDER BY s.row_label, s.grid_col`, showID, theatreID, session)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()

	seats := []seatOut{}
	for rows.Next() {
		var s seatOut
		if err := rows.Scan(&s.ID, &s.Label, &s.Row, &s.Number, &s.Col, &s.Section,
			&s.Booked, &s.Held, &s.Mine); err != nil {
			serverError(w, err)
			return
		}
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