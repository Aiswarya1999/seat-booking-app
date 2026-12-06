// cart.go: the checkout cart with seat holds.
//
//   GET    /api/cart?session=ID    -> the customer's cart (empty if nothing is held)
//   PUT    /api/cart/show          -> set the seats held for ONE show (empty list = remove that show)
//   DELETE /api/cart?session=ID    -> clear the whole checkout (releases every hold)
//   POST   /api/cart/checkout      -> turn all held seats into bookings (one booking per show)
//
// RULES
//   - All seats in one checkout must belong to ONE theatre (409 cart_other_theatre otherwise).
//   - Seats are held for settings.HoldMinutes (5). The whole checkout shares ONE expiry:
//     it starts at the first hold and is not extended by adding more seats.
//   - An expired hold is ignored everywhere and can be taken over by anyone.
//   - There is no login: a random session id made by the browser identifies the customer.
//   - Every cart operation for one session runs one at a time (advisory lock), so a
//     double-click or two open tabs cannot corrupt a cart.
package handlers

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The browser makes a random id (a UUID). It is validated so nothing odd reaches the database.
var sessionRe = regexp.MustCompile(`^[A-Za-z0-9-]{16,64}$`)

// rowsQuerier is anything that can run Query: the pool and a transaction both qualify.
type rowsQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// ---------- what the cart looks like to the browser ----------

type cartSeat struct {
	ID    int    `json:"id"`
	Label string `json:"label"` // seat name from seat_master, e.g. "A5"
}

type cartItem struct { // one show in the cart
	ShowID   int        `json:"showId"`
	Movie    string     `json:"movie"`
	StartsAt time.Time  `json:"startsAt"`
	EndsAt   time.Time  `json:"endsAt"`
	Seats    []cartSeat `json:"seats"`
}

type cartOut struct {
	TheatreID   int        `json:"theatreId"`   // 0 when the cart is empty
	Theatre     string     `json:"theatre"`
	TotalSeats  int        `json:"totalSeats"`
	SecondsLeft int        `json:"secondsLeft"` // measured by the DATABASE clock, so the browser's clock cannot cheat
	Items       []cartItem `json:"items"`
}

// ---------- helpers ----------

// seatNames runs a query that returns one text column and collects it into a list.
// (It fully reads and closes the rows, so it is safe to call inside a transaction.)
func seatNames(ctx context.Context, q rowsQuerier, sql string, args ...any) ([]string, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

// lockSession makes all cart operations of ONE session run one after another.
// The lock is released automatically when the transaction ends.
func lockSession(ctx context.Context, tx pgx.Tx, session string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, session)
	return err
}

// loadCart reads the customer's ACTIVE (not expired) holds and groups them by show.
func (a *API) loadCart(ctx context.Context, q rowsQuerier, session string) (cartOut, error) {
	cart := cartOut{Items: []cartItem{}}

	rows, err := q.Query(ctx, `
		SELECT h.show_id, sh.theatre_id, t.name, m.title, sh.starts_at, sh.ends_at,
		       se.id, se.seat_name,
		       EXTRACT(EPOCH FROM (h.expires_at - now()))::float8
		FROM seat_holds h
		JOIN shows          sh ON sh.id = h.show_id
		JOIN theatre_master t  ON t.id  = sh.theatre_id
		JOIN movie_master   m  ON m.id  = sh.movie_id
		JOIN seat_master    se ON se.id = h.seat_id
		WHERE h.session_id = $1 AND h.expires_at > now()
		ORDER BY sh.starts_at, h.show_id, se.row_label, se.seat_number`, session)
	if err != nil {
		return cart, err
	}
	defer rows.Close()

	index := map[int]int{} // show id -> position in cart.Items
	minSecs := math.MaxFloat64
	for rows.Next() {
		var showID, theatreID, seatID int
		var theatre, movie, seatName string
		var starts, ends time.Time
		var secs float64
		if err := rows.Scan(&showID, &theatreID, &theatre, &movie, &starts, &ends,
			&seatID, &seatName, &secs); err != nil {
			return cart, err
		}

		i, seen := index[showID]
		if !seen {
			cart.Items = append(cart.Items, cartItem{
				ShowID: showID, Movie: movie,
				StartsAt: starts.In(a.Loc), EndsAt: ends.In(a.Loc),
				Seats: []cartSeat{},
			})
			i = len(cart.Items) - 1
			index[showID] = i
		}
		cart.Items[i].Seats = append(cart.Items[i].Seats, cartSeat{ID: seatID, Label: seatName})
		cart.TheatreID, cart.Theatre = theatreID, theatre
		cart.TotalSeats++
		if secs < minSecs {
			minSecs = secs
		}
	}
	if err := rows.Err(); err != nil {
		return cart, err
	}

	if cart.TotalSeats > 0 {
		cart.SecondsLeft = int(math.Ceil(minSecs))
		if cart.SecondsLeft < 1 {
			cart.SecondsLeft = 1
		}
	}
	return cart, nil
}

// respondCart loads the cart and sends it as the response.
func (a *API) respondCart(w http.ResponseWriter, r *http.Request, session string) {
	cart, err := a.loadCart(r.Context(), a.Pool, session)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cart)
}

func badSession(w http.ResponseWriter) {
	writeError(w, http.StatusBadRequest, "invalid_session",
		"Your browser session is not valid. Please refresh the page.")
}

// ---------- GET /api/cart?session=ID ----------

func (a *API) GetCart(w http.ResponseWriter, r *http.Request) {
	session := r.URL.Query().Get("session")
	if !sessionRe.MatchString(session) {
		badSession(w)
		return
	}
	a.respondCart(w, r, session)
}

// ---------- DELETE /api/cart?session=ID ----------

// ClearCart releases every seat the customer holds, at once.
func (a *API) ClearCart(w http.ResponseWriter, r *http.Request) {
	session := r.URL.Query().Get("session")
	if !sessionRe.MatchString(session) {
		badSession(w)
		return
	}
	if _, err := a.Pool.Exec(r.Context(),
		`DELETE FROM seat_holds WHERE session_id = $1`, session); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cartOut{Items: []cartItem{}})
}

// ---------- PUT /api/cart/show ----------

type setCartReq struct {
	SessionID string `json:"sessionId"`
	ShowID    int    `json:"showId"`
	SeatIDs   []int  `json:"seatIds"` // the COMPLETE list of seats held for this show (empty = remove the show)
}

// SetCartShow makes the customer's holds for ONE show exactly equal to seatIds.
// It is all-or-nothing: if any seat is unavailable, nothing changes.
func (a *API) SetCartShow(w http.ResponseWriter, r *http.Request) {
	var in setCartReq
	if !decodeJSON(w, r, &in) {
		return
	}
	if !sessionRe.MatchString(in.SessionID) {
		badSession(w)
		return
	}
	if in.ShowID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_show", "Please choose a show")
		return
	}

	ctx := r.Context()

	cfg, err := loadSettings(ctx, a.Pool)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(in.SeatIDs) > cfg.MaxSeats {
		writeError(w, http.StatusBadRequest, "invalid_seats",
			fmt.Sprintf("You can hold at most %d seats per show", cfg.MaxSeats))
		return
	}
	// Sorted order: duplicates become neighbours, and every request touches seats in the
	// same order, which prevents deadlocks.
	sort.Ints(in.SeatIDs)
	for i, id := range in.SeatIDs {
		if id <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_seats", "Seat ids must be positive numbers")
			return
		}
		if i > 0 && in.SeatIDs[i-1] == id {
			writeError(w, http.StatusBadRequest, "invalid_seats", "The same seat was selected twice")
			return
		}
	}

	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)

	if err := lockSession(ctx, tx, in.SessionID); err != nil {
		serverError(w, err)
		return
	}

	// ---- Removing a show from the checkout ----
	if len(in.SeatIDs) == 0 {
		if _, err := tx.Exec(ctx,
			`DELETE FROM seat_holds WHERE session_id = $1 AND show_id = $2`,
			in.SessionID, in.ShowID); err != nil {
			serverError(w, err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			serverError(w, err)
			return
		}
		a.respondCart(w, r, in.SessionID)
		return
	}

	// ---- 1. The show must exist and must not have started (DB clock) ----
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

	// ---- 2. THE SAME-THEATRE RULE: does the checkout already hold seats in ANOTHER theatre? ----
	var otherTheatre string
	err = tx.QueryRow(ctx, `
		SELECT t.name
		FROM seat_holds h
		JOIN shows          sh ON sh.id = h.show_id
		JOIN theatre_master t  ON t.id  = sh.theatre_id
		WHERE h.session_id = $1 AND h.expires_at > now() AND sh.theatre_id <> $2
		LIMIT 1`, in.SessionID, theatreID).Scan(&otherTheatre)
	if err == nil { // a row came back: the checkout belongs to a different theatre
		writeError(w, http.StatusConflict, "cart_other_theatre", fmt.Sprintf(
			"Your checkout already has tickets from %s. Complete or clear that checkout before adding tickets from another theatre.",
			otherTheatre))
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) { // ErrNoRows means "no other theatre", which is good
		serverError(w, err)
		return
	}

	// ---- 3. Every seat must belong to THIS show's theatre ----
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

	// ---- 4. No seat may already be booked ----
	booked, err := seatNames(ctx, tx, `
		SELECT se.seat_name
		FROM booking_seats bs
		JOIN seat_master se ON se.id = bs.seat_id
		WHERE bs.show_id = $1 AND bs.active AND bs.seat_id = ANY($2)
		ORDER BY se.row_label, se.seat_number`, in.ShowID, in.SeatIDs)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(booked) > 0 {
		writeError(w, http.StatusConflict, "seat_taken",
			"Seat(s) "+strings.Join(booked, ", ")+" were just booked by someone else. Please pick different seats.")
		return
	}

	// ---- 5. The checkout may hold at most max_cart_seats seats in total ----
	var others int
	err = tx.QueryRow(ctx, `
		SELECT count(*) FROM seat_holds
		WHERE session_id = $1 AND expires_at > now() AND show_id <> $2`,
		in.SessionID, in.ShowID).Scan(&others)
	if err != nil {
		serverError(w, err)
		return
	}
	if others+len(in.SeatIDs) > cfg.MaxCartSeats {
		writeError(w, http.StatusConflict, "cart_full", fmt.Sprintf(
			"Your checkout can hold at most %d tickets. Remove some, or complete this checkout first.",
			cfg.MaxCartSeats))
		return
	}

	// ---- 6. The expiry. An existing checkout KEEPS its deadline; a new one starts now + hold minutes. ----
	var expires time.Time
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(min(expires_at), now() + make_interval(mins => $2::int))
		FROM seat_holds
		WHERE session_id = $1 AND expires_at > now()`,
		in.SessionID, cfg.HoldMinutes).Scan(&expires)
	if err != nil {
		serverError(w, err)
		return
	}

	// ---- 7. Make this show's holds EXACTLY equal to the requested seats ----
	// First release seats of this show that are no longer wanted:
	if _, err := tx.Exec(ctx, `
		DELETE FROM seat_holds
		WHERE session_id = $1 AND show_id = $2 AND NOT (seat_id = ANY($3))`,
		in.SessionID, in.ShowID, in.SeatIDs); err != nil {
		serverError(w, err)
		return
	}

	// Then hold the wanted seats in ONE statement. ON CONFLICT is what makes this safe when
	// two customers want the same seat: a seat row already held by SOMEONE ELSE (and not
	// expired) is left alone, so it is not returned, and we notice the count is short.
	// An EXPIRED hold is taken over, and our own hold is simply refreshed.
	got := 0
	rows, err := tx.Query(ctx, `
		INSERT INTO seat_holds (session_id, show_id, seat_id, expires_at)
		SELECT $1::text, $2::int, s, $4::timestamptz FROM unnest($3::int[]) AS s ORDER BY s
		ON CONFLICT (show_id, seat_id) DO UPDATE
		   SET session_id = EXCLUDED.session_id,
		       expires_at = EXCLUDED.expires_at,
		       created_at = now()
		   WHERE seat_holds.expires_at <= now()
		      OR seat_holds.session_id = EXCLUDED.session_id
		RETURNING seat_id`,
		in.SessionID, in.ShowID, in.SeatIDs, expires)
	if err == nil {
		for rows.Next() {
			got++
		}
		rows.Close()
		err = rows.Err()
	}
	if err != nil {
		tx.Rollback(ctx)
		if hasPgCode(err, "40P01") || hasPgCode(err, "40001") { // deadlock and similar
			writeError(w, http.StatusConflict, "conflict_retry",
				"Many people are booking at once. Please try again.")
			return
		}
		serverError(w, err)
		return
	}

	// Some seat is held by another customer: undo EVERYTHING (the delete above too)
	if got != len(in.SeatIDs) {
		tx.Rollback(ctx)
		names, _ := seatNames(ctx, a.Pool, `
			SELECT se.seat_name
			FROM seat_holds h
			JOIN seat_master se ON se.id = h.seat_id
			WHERE h.show_id = $1 AND h.seat_id = ANY($2)
			  AND h.expires_at > now() AND h.session_id <> $3
			ORDER BY se.row_label, se.seat_number`, in.ShowID, in.SeatIDs, in.SessionID)
		msg := "Some of those seats are being held by another customer for a few minutes. Please pick different seats."
		if len(names) > 0 {
			msg = "Seat(s) " + strings.Join(names, ", ") +
				" are being held by another customer for a few minutes. Please pick different seats."
		}
		writeError(w, http.StatusConflict, "seat_held", msg)
		return
	}

	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}
	a.respondCart(w, r, in.SessionID)
}

// ---------- POST /api/cart/checkout ----------

type checkoutReq struct {
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	Phone     string `json:"phone"`
}

// CheckoutCart turns every seat the customer holds into bookings: ONE booking per show,
// all in ONE transaction. If anything fails, nothing is booked.
func (a *API) CheckoutCart(w http.ResponseWriter, r *http.Request) {
	var in checkoutReq
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Phone = strings.TrimSpace(in.Phone)
	if !sessionRe.MatchString(in.SessionID) {
		badSession(w)
		return
	}
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 100 {
		writeError(w, http.StatusBadRequest, "invalid_name", "Name is required (maximum 100 characters)")
		return
	}
	if !phoneRe.MatchString(in.Phone) {
		writeError(w, http.StatusBadRequest, "invalid_phone", "Phone number must be exactly 10 digits")
		return
	}

	ctx := r.Context()
	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		serverError(w, err)
		return
	}
	defer tx.Rollback(ctx)

	if err := lockSession(ctx, tx, in.SessionID); err != nil {
		serverError(w, err)
		return
	}

	// Lock and read ALL of this customer's holds (expired ones included, so we can tell
	// "expired" apart from "never had any").
	type hold struct {
		showID, seatID int
		expired        bool
	}
	rows, err := tx.Query(ctx, `
		SELECT show_id, seat_id, expires_at <= now()
		FROM seat_holds
		WHERE session_id = $1
		ORDER BY show_id, seat_id
		FOR UPDATE`, in.SessionID)
	if err != nil {
		serverError(w, err)
		return
	}
	var holds []hold
	for rows.Next() {
		var h hold
		if err := rows.Scan(&h.showID, &h.seatID, &h.expired); err != nil {
			rows.Close()
			serverError(w, err)
			return
		}
		holds = append(holds, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}

	if len(holds) == 0 {
		writeError(w, http.StatusConflict, "cart_empty",
			"Your checkout is empty (your hold may have expired). Please choose your seats again.")
		return
	}

	// Group the seats by show (the query was ordered by show, so showOrder is in order)
	var showOrder []int
	seatsByShow := map[int][]int{}
	anyExpired := false
	for _, h := range holds {
		if h.expired {
			anyExpired = true
		}
		if _, seen := seatsByShow[h.showID]; !seen {
			showOrder = append(showOrder, h.showID)
		}
		seatsByShow[h.showID] = append(seatsByShow[h.showID], h.seatID)
	}

	// The time ran out: release everything and say so
	if anyExpired {
		if _, err := tx.Exec(ctx, `DELETE FROM seat_holds WHERE session_id = $1`, in.SessionID); err != nil {
			serverError(w, err)
			return
		}
		if err := tx.Commit(ctx); err != nil {
			serverError(w, err)
			return
		}
		writeError(w, http.StatusConflict, "hold_expired",
			"Your hold ended before the booking was confirmed, so the seats were released. Please choose your seats again.")
		return
	}

	// A show that has started cannot be booked any more
	for _, showID := range showOrder {
		var title string
		var started bool
		err := tx.QueryRow(ctx, `
			SELECT m.title, sh.starts_at <= now()
			FROM shows sh JOIN movie_master m ON m.id = sh.movie_id
			WHERE sh.id = $1`, showID).Scan(&title, &started)
		if err != nil {
			serverError(w, err)
			return
		}
		if started {
			writeError(w, http.StatusConflict, "show_started",
				title+" has already started. Remove it from your checkout and try again.")
			return
		}
	}

	// Create ONE booking per show, with all its seats
	bookingIDs := []int{}
	for _, showID := range showOrder {
		var bookingID int
		err := tx.QueryRow(ctx, `
			INSERT INTO bookings (show_id, customer_name, phone, status)
			VALUES ($1, $2, $3, (SELECT code FROM status_master WHERE role = 'BOOKED'))
			RETURNING id`, showID, in.Name, in.Phone).Scan(&bookingID)
		if err != nil {
			serverError(w, err)
			return
		}

		// If one of these seats was booked directly by someone else, the unique index
		// rejects it (23505) and the WHOLE checkout rolls back.
		_, err = tx.Exec(ctx, `
			INSERT INTO booking_seats (booking_id, show_id, seat_id)
			SELECT $1::int, $2::int, s FROM unnest($3::int[]) AS s ORDER BY s`,
			bookingID, showID, seatsByShow[showID])
		if err != nil {
			tx.Rollback(ctx)
			switch {
			case hasPgCode(err, "23505"):
				a.dropBookedHolds(w, r, in.SessionID)
			case hasPgCode(err, "40P01"), hasPgCode(err, "40001"):
				writeError(w, http.StatusConflict, "conflict_retry",
					"Many people are booking at once. Please try again.")
			default:
				serverError(w, err)
			}
			return
		}
		bookingIDs = append(bookingIDs, bookingID)
	}

	// The seats are booked now, so the holds are no longer needed
	if _, err := tx.Exec(ctx, `DELETE FROM seat_holds WHERE session_id = $1`, in.SessionID); err != nil {
		serverError(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		serverError(w, err)
		return
	}

	bookings, err := a.queryBookings(ctx, "b.id = ANY($1)", bookingIDs)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(bookings, func(i, j int) bool { return bookings[i].StartsAt.Before(bookings[j].StartsAt) })
	writeJSON(w, http.StatusCreated, map[string]any{"bookings": bookings})
}

// dropBookedHolds is the rare case where a held seat was booked by someone else anyway.
// It removes those seats from the customer's checkout and explains what happened.
func (a *API) dropBookedHolds(w http.ResponseWriter, r *http.Request, session string) {
	ctx := r.Context()

	names, _ := seatNames(ctx, a.Pool, `
		SELECT m.title || ' ' || se.seat_name
		FROM seat_holds h
		JOIN booking_seats bs ON bs.show_id = h.show_id AND bs.seat_id = h.seat_id AND bs.active
		JOIN seat_master   se ON se.id = h.seat_id
		JOIN shows         sh ON sh.id = h.show_id
		JOIN movie_master  m  ON m.id  = sh.movie_id
		WHERE h.session_id = $1
		ORDER BY sh.starts_at, se.row_label, se.seat_number`, session)

	a.Pool.Exec(ctx, `
		DELETE FROM seat_holds h
		USING booking_seats bs
		WHERE h.session_id = $1
		  AND bs.show_id = h.show_id AND bs.seat_id = h.seat_id AND bs.active`, session)

	msg := "Some seats in your checkout were just booked by someone else."
	if len(names) > 0 {
		msg = "These seats were just booked by someone else: " + strings.Join(names, ", ") + "."
	}
	writeError(w, http.StatusConflict, "seat_taken",
		msg+" They were removed from your checkout. Please review it and try again.")
}