// bookings.go: the booking engine (create, list, cancel).
//
// SAFETY AGAINST DOUBLE-BOOKING has two layers:
//   1. Validation and checks in this code (friendly error messages).
//   2. The database's partial unique index uniq_active_seat_per_show.
//      This is the FINAL guarantee: even if two requests pass the checks at
//      the same instant, PostgreSQL lets only one of them insert the seat.
//
// Data-driven parts:
//   - Seat limits come from admin_master (loadSettings).
//   - Statuses come from status_master: the code asks for the status whose ROLE is
//     'BOOKED' or 'CANCELLED' instead of hard-coding the words.
//   - Seat names come from seat_master.seat_name.
package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Exactly 10 digits (the assignment's phone rule).
var phoneRe = regexp.MustCompile(`^[0-9]{10}$`)

// ---------- small helpers ----------

// decodeJSON reads the request body into dst. It rejects bodies over 1 MB,
// malformed JSON, wrong field types and unknown fields.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json",
			"Request body is not valid JSON or has wrong field types")
		return false
	}
	return true
}

// hasPgCode reports whether err is a PostgreSQL error with the given code.
// 23505 = unique violation, 23P01 = exclusion violation,
// 40P01 = deadlock, 40001 = serialization failure.
func hasPgCode(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}

// ---------- the booking shape sent back to the client ----------

type bookingOut struct {
	ID           int       `json:"id"`
	Status       string    `json:"status"`      // the status code, e.g. CONFIRMED
	StatusLabel  string    `json:"statusLabel"` // what users see (from status_master.label)
	IsCancelled  bool      `json:"isCancelled"` // true when the status has the CANCELLED role
	CustomerName string    `json:"customerName"`
	Phone        string    `json:"phone"`
	CreatedAt    time.Time `json:"createdAt"`
	ShowID       int       `json:"showId"`
	Theatre      string    `json:"theatre"`
	Movie        string    `json:"movie"`
	StartsAt     time.Time `json:"startsAt"`
	EndsAt       time.Time `json:"endsAt"`
	Seats        []string  `json:"seats"`     // seat names, e.g. ["A1","A2"]
	CanCancel    bool      `json:"canCancel"` // booked AND show not started
}

// queryBookings loads bookings matching a WHERE condition.
// "where" is fixed text written in this file (never user input), and the
// user's value is passed separately as arg, so there is no SQL injection.
func (a *API) queryBookings(ctx context.Context, where string, arg any) ([]bookingOut, error) {
	rows, err := a.Pool.Query(ctx, `
		SELECT b.id, b.status, st.label, (st.role = 'CANCELLED'),
		       b.customer_name, b.phone, b.created_at,
		       sh.id, t.name, m.title, sh.starts_at, sh.ends_at,
		       (st.role = 'BOOKED' AND sh.starts_at > now()) AS can_cancel,
		       -- all seat names of the booking, sorted, as one list
		       array_agg(se.seat_name ORDER BY se.row_label, se.seat_number)
		FROM bookings b
		JOIN status_master  st ON st.code = b.status
		JOIN shows          sh ON sh.id   = b.show_id
		JOIN theatre_master t  ON t.id    = sh.theatre_id
		JOIN movie_master   m  ON m.id    = sh.movie_id
		JOIN booking_seats  bs ON bs.booking_id = b.id
		JOIN seat_master    se ON se.id   = bs.seat_id
		WHERE `+where+`
		GROUP BY b.id, st.code, sh.id, t.id, m.id
		ORDER BY b.created_at DESC, b.id DESC`, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []bookingOut{}
	for rows.Next() {
		var b bookingOut
		if err := rows.Scan(&b.ID, &b.Status, &b.StatusLabel, &b.IsCancelled,
			&b.CustomerName, &b.Phone, &b.CreatedAt,
			&b.ShowID, &b.Theatre, &b.Movie, &b.StartsAt, &b.EndsAt,
			&b.CanCancel, &b.Seats); err != nil {
			return nil, err
		}
		b.StartsAt = b.StartsAt.In(a.Loc)
		b.EndsAt = b.EndsAt.In(a.Loc)
		out = append(out, b)
	}
	return out, rows.Err()
}

// ---------- POST /api/bookings ----------

type createReq struct {
	ShowID  int    `json:"showId"`
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	SeatIDs []int  `json:"seatIds"`
}

// validate cleans the input and returns an error code + message ("" if OK).
// minSeats and maxSeats come from admin_master.
func (in *createReq) validate(minSeats, maxSeats int) (code, msg string) {
	in.Name = strings.TrimSpace(in.Name)
	in.Phone = strings.TrimSpace(in.Phone)

	if in.ShowID <= 0 {
		return "invalid_show", "Please choose a show"
	}
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 100 {
		return "invalid_name", "Name is required (maximum 100 characters)"
	}
	if !phoneRe.MatchString(in.Phone) {
		return "invalid_phone", "Phone number must be exactly 10 digits"
	}
	if len(in.SeatIDs) < minSeats {
		return "invalid_seats", fmt.Sprintf("Please select at least %d seat(s)", minSeats)
	}
	if len(in.SeatIDs) > maxSeats {
		// The message is built from the setting, so it can never go out of date
		return "invalid_seats", fmt.Sprintf("You can book at most %d seats at a time", maxSeats)
	}
	// Sorting does two jobs: duplicates become neighbours (easy to detect), and
	// every request locks seats in the SAME order, which prevents deadlocks.
	sort.Ints(in.SeatIDs)
	for i, id := range in.SeatIDs {
		if id <= 0 {
			return "invalid_seats", "Seat ids must be positive numbers"
		}
		if i > 0 && in.SeatIDs[i-1] == id {
			return "invalid_seats", "The same seat was selected twice"
		}
	}
	return "", ""
}

func (a *API) CreateBooking(w http.ResponseWriter, r *http.Request) {
	var in createReq
	if !decodeJSON(w, r, &in) {
		return
	}

	ctx := r.Context()

	// The seat limits live in the database (admin_master)
	cfg, err := loadSettings(ctx, a.Pool)
	if err != nil {
		serverError(w, err)
		return
	}
	if code, msg := in.validate(cfg.MinSeats, cfg.MaxSeats); code != "" {
		writeError(w, http.StatusBadRequest, code, msg)
		return
	}

	// Everything below is ONE transaction: all or nothing.
	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	// If we return before Commit, this undoes everything.
	// (After a successful Commit it does nothing.)
	defer tx.Rollback(ctx)

	// Step 1: does the show exist, and has it started? The DATABASE clock
	// decides, so a client with a wrong clock cannot cheat.
	var theatreID int
	var started bool
	err = tx.QueryRow(ctx,
		`SELECT theatre_id, starts_at <= now() FROM shows WHERE id = $1`,
		in.ShowID).Scan(&theatreID, &started)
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
			"This show has already started, so booking is closed")
		return
	}

	// Step 2: every selected seat must belong to THIS show's theatre.
	var found int
	err = tx.QueryRow(ctx,
		`SELECT count(*) FROM seat_master WHERE theatre_id = $1 AND id = ANY($2)`,
		theatreID, in.SeatIDs).Scan(&found)
	if err != nil {
		serverError(w, err)
		return
	}
	if found != len(in.SeatIDs) {
		writeError(w, http.StatusBadRequest, "invalid_seat",
			"One or more seats do not exist in this theatre")
		return
	}
	// Step 2b: seats that are being held in someone's checkout cannot be booked directly.
	// (The unique index on booking_seats still guards against double-booking in every case.)
	heldNames, err := seatNames(ctx, tx, `
		SELECT se.seat_name
		FROM seat_holds h
		JOIN seat_master se ON se.id = h.seat_id
		WHERE h.show_id = $1 AND h.seat_id = ANY($2) AND h.expires_at > now()
		ORDER BY se.row_label, se.seat_number`, in.ShowID, in.SeatIDs)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(heldNames) > 0 {
		writeError(w, http.StatusConflict, "seat_held",
			"Seat(s) "+strings.Join(heldNames, ", ")+" are being held by another customer for a few minutes. Please pick different seats.")
		return
	}
	// Step 3: create the booking row. The status is the one whose role is BOOKED.
	var bookingID int
	err = tx.QueryRow(ctx,
		`INSERT INTO bookings (show_id, customer_name, phone, status)
		 VALUES ($1, $2, $3, (SELECT code FROM status_master WHERE role = 'BOOKED'))
		 RETURNING id`,
		in.ShowID, in.Name, in.Phone).Scan(&bookingID)
	if err != nil {
		serverError(w, err)
		return
	}

	// Step 4: insert ALL seats in ONE statement, in sorted order.
	// If any seat is already actively booked for this show, PostgreSQL raises a
	// unique violation (23505) and NOTHING from this statement is kept.
	_, err = tx.Exec(ctx, `
		INSERT INTO booking_seats (booking_id, show_id, seat_id)
		SELECT $1, $2, s FROM unnest($3::int[]) AS s ORDER BY s`,
		bookingID, in.ShowID, in.SeatIDs)
	if err != nil {
		tx.Rollback(ctx) // end the failed transaction before querying again
		switch {
		case hasPgCode(err, "23505"): // someone else got a seat first
			a.seatTaken(w, r, in.ShowID, in.SeatIDs)
		case hasPgCode(err, "40P01"), hasPgCode(err, "40001"): // deadlock etc.
			writeError(w, http.StatusConflict, "conflict_retry",
				"Many people are booking at once. Please try again.")
		default:
			serverError(w, err)
		}
		return
	}

	// Step 5: save everything permanently.
	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}

	// Send the saved booking back (201 Created).
	list, err := a.queryBookings(ctx, "b.id = $1", bookingID)
	if err != nil || len(list) == 0 {
		serverError(w, errors.New("could not reload booking"))
		return
	}
	writeJSON(w, http.StatusCreated, list[0])
}

// seatTaken builds the friendly 409 message by naming the seats that are
// now booked. It runs AFTER the transaction was rolled back.
func (a *API) seatTaken(w http.ResponseWriter, r *http.Request, showID int, seatIDs []int) {
	rows, err := a.Pool.Query(r.Context(), `
		SELECT se.seat_name
		FROM booking_seats bs
		JOIN seat_master se ON se.id = bs.seat_id
		WHERE bs.show_id = $1 AND bs.active AND bs.seat_id = ANY($2)
		ORDER BY se.row_label, se.seat_number`, showID, seatIDs)
	labels := []string{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var l string
			if rows.Scan(&l) == nil {
				labels = append(labels, l)
			}
		}
	}

	msg := "Some of the seats you selected were just taken by someone else. Please pick different seats."
	if len(labels) > 0 {
		msg = "Seat(s) " + strings.Join(labels, ", ") +
			" were just taken by someone else. Please pick different seats."
	}
	writeError(w, http.StatusConflict, "seat_taken", msg)
}

// ---------- GET /api/bookings?phone=... ----------

func (a *API) ListBookings(w http.ResponseWriter, r *http.Request) {
	phone := strings.TrimSpace(r.URL.Query().Get("phone"))
	if !phoneRe.MatchString(phone) {
		writeError(w, http.StatusBadRequest, "invalid_phone",
			"Phone number must be exactly 10 digits")
		return
	}
	list, err := a.queryBookings(r.Context(), "b.phone = $1", phone)
	if err != nil {
		serverError(w, err)
		return
	}
	// No bookings is NOT an error: 200 with an empty list.
	writeJSON(w, http.StatusOK, list)
}

// ---------- POST /api/bookings/{id}/cancel ----------

type cancelReq struct {
	Phone string `json:"phone"`
}

func (a *API) CancelBooking(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r, "id")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "Booking id must be a positive number")
		return
	}
	var in cancelReq
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Phone = strings.TrimSpace(in.Phone)
	if !phoneRe.MatchString(in.Phone) {
		writeError(w, http.StatusBadRequest, "invalid_phone",
			"Phone number must be exactly 10 digits")
		return
	}

	ctx := r.Context()
	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)

	// FOR UPDATE locks this booking row until we finish. If two cancel requests
	// arrive together, the second WAITS, then sees the CANCELLED role.
	var role, phone string
	var started bool
	err = tx.QueryRow(ctx, `
		SELECT st.role, b.phone, sh.starts_at <= now()
		FROM bookings b
		JOIN status_master st ON st.code = b.status
		JOIN shows sh ON sh.id = b.show_id
		WHERE b.id = $1
		FOR UPDATE OF b`, id).Scan(&role, &phone, &started)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "booking_not_found", "Booking not found")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}

	// There is no login, so the phone number is our proof of ownership.
	if phone != in.Phone {
		writeError(w, http.StatusForbidden, "phone_mismatch",
			"That phone number does not match this booking")
		return
	}
	if role == "CANCELLED" {
		writeError(w, http.StatusConflict, "already_cancelled",
			"This booking is already cancelled")
		return
	}
	// ASSUMPTION (documented in DECISIONS.md): no cancelling once a show has started.
	if started {
		writeError(w, http.StatusConflict, "show_started",
			"This show has already started, so the booking can no longer be cancelled")
		return
	}

	// Mark the booking cancelled (the status whose role is CANCELLED) and free its seats.
	// active = false removes the seats from the unique index, so they can be booked again at once.
	if _, err := tx.Exec(ctx, `
		UPDATE bookings
		SET status = (SELECT code FROM status_master WHERE role = 'CANCELLED'),
		    cancelled_at = now()
		WHERE id = $1`, id); err != nil {
		serverError(w, err)
		return
	}
	if _, err := tx.Exec(ctx,
		`UPDATE booking_seats SET active = false WHERE booking_id = $1`, id); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}

	list, err := a.queryBookings(ctx, "b.id = $1", id)
	if err != nil || len(list) == 0 {
		serverError(w, errors.New("could not reload booking"))
		return
	}
	writeJSON(w, http.StatusOK, list[0])
}