// admin_catalog.go: admin endpoints to ADD movies and theatres.
//   POST /api/admin/movies
//   POST /api/admin/theatres
// (To update or remove, use SQL on movie_master / theatre_master.)
package handlers

import (
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// refreshSchedule asks main.go to create any missing shows right now,
// so a new theatre or movie shows up immediately.
func (a *API) refreshSchedule() {
	if a.RefreshSchedule != nil {
		a.RefreshSchedule()
	}
}

// ---------- POST /api/admin/movies ----------

type createMovieReq struct {
	Title           string `json:"title"`
	DurationMinutes int    `json:"durationMinutes"`
}

func (a *API) CreateMovie(w http.ResponseWriter, r *http.Request) {
	var in createMovieReq
	if !decodeJSON(w, r, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if n := utf8.RuneCountInString(in.Title); n < 1 || n > 150 {
		writeError(w, http.StatusBadRequest, "invalid_title", "Movie title is required (maximum 150 characters)")
		return
	}
	if in.DurationMinutes < 1 || in.DurationMinutes > 600 {
		writeError(w, http.StatusBadRequest, "invalid_duration", "Length must be between 1 and 600 minutes")
		return
	}

	var id int
	err := a.Pool.QueryRow(r.Context(),
		`INSERT INTO movie_master (title, duration_minutes) VALUES ($1, $2) RETURNING id`,
		in.Title, in.DurationMinutes).Scan(&id)
	if hasPgCode(err, "23505") { // title is UNIQUE
		writeError(w, http.StatusConflict, "movie_exists", "A movie with this title already exists")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}

	a.refreshSchedule() // new theatres rotate in the new movie; existing slots keep their movies
	writeJSON(w, http.StatusCreated, movieOut{ID: id, Title: in.Title, DurationMin: in.DurationMinutes})
}

// ---------- POST /api/admin/theatres ----------

type createTheatreReq struct {
	Name             string `json:"name"`
	RowsCount        int    `json:"rowsCount"`
	SeatsPerRow      int    `json:"seatsPerRow"`
	AisleAfter       []int  `json:"aisleAfter"`
	SectionSplitRow  *int   `json:"sectionSplitRow"` // null = one section for every row
	FrontSection     string `json:"frontSection"`
	RearSection      string `json:"rearSection"`
	FirstShowTime    string `json:"firstShowTime"` // "09:00"
	CutoffTime       string `json:"cutoffTime"`    // "00:30"
	CutoffNextDay    bool   `json:"cutoffNextDay"`
	ShowsPerDay      int    `json:"showsPerDay"`
	GapMinutes       int    `json:"gapMinutes"`
	StartMovieOffset int    `json:"startMovieOffset"`
}

// validate checks and cleans the input. It returns an error code and message ("" if all is fine).
func (in *createTheatreReq) validate() (code, msg string) {
	in.Name = strings.TrimSpace(in.Name)
	in.FrontSection = strings.TrimSpace(in.FrontSection)
	in.RearSection = strings.TrimSpace(in.RearSection)
	if in.FrontSection == "" {
		in.FrontSection = "Main"
	}
	if in.RearSection == "" {
		in.RearSection = in.FrontSection
	}

	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 100 {
		return "invalid_name", "Theatre name is required (maximum 100 characters)"
	}
	if in.RowsCount < 1 || in.RowsCount > 26 {
		return "invalid_layout", "Rows must be between 1 and 26"
	}
	if in.SeatsPerRow < 1 || in.SeatsPerRow > 40 {
		return "invalid_layout", "Seats per row must be between 1 and 40"
	}

	// Aisles must sit between seats: after seat 1 up to after seat (seatsPerRow - 1), no repeats
	sort.Ints(in.AisleAfter)
	for i, col := range in.AisleAfter {
		if col < 1 || col >= in.SeatsPerRow {
			return "invalid_aisle", "Each aisle must come after a seat between 1 and one less than the seats per row"
		}
		if i > 0 && in.AisleAfter[i-1] == col {
			return "invalid_aisle", "The same aisle was entered twice"
		}
	}
	if in.AisleAfter == nil {
		in.AisleAfter = []int{} // an empty list, not NULL
	}

	if in.SectionSplitRow != nil && (*in.SectionSplitRow < 1 || *in.SectionSplitRow >= in.RowsCount) {
		return "invalid_section", "The section split row must be between 1 and one less than the number of rows"
	}
	if utf8.RuneCountInString(in.FrontSection) > 40 || utf8.RuneCountInString(in.RearSection) > 40 {
		return "invalid_section", "Section names can be at most 40 characters"
	}

	first, err := time.Parse("15:04", strings.TrimSpace(in.FirstShowTime))
	if err != nil {
		return "invalid_time", "First show time must look like 09:00"
	}
	cutoff, err := time.Parse("15:04", strings.TrimSpace(in.CutoffTime))
	if err != nil {
		return "invalid_time", "Last show end time must look like 00:30"
	}
	if !in.CutoffNextDay && !cutoff.After(first) {
		return "invalid_time", "The last show must end after the first show starts (tick 'after midnight' if it ends past midnight)"
	}
	in.FirstShowTime = first.Format("15:04")
	in.CutoffTime = cutoff.Format("15:04")

	if in.ShowsPerDay < 1 || in.ShowsPerDay > 10 {
		return "invalid_schedule", "Shows per day must be between 1 and 10"
	}
	if in.GapMinutes < 0 || in.GapMinutes > 120 {
		return "invalid_schedule", "Gap between shows must be between 0 and 120 minutes"
	}
	if in.StartMovieOffset < 0 || in.StartMovieOffset > 1000 {
		return "invalid_schedule", "Starting movie number is out of range"
	}
	return "", ""
}

func (a *API) CreateTheatre(w http.ResponseWriter, r *http.Request) {
	var in createTheatreReq
	if !decodeJSON(w, r, &in) {
		return
	}
	if code, msg := in.validate(); code != "" {
		writeError(w, http.StatusBadRequest, code, msg)
		return
	}

	// One INSERT. The database trigger creates all the seats from rows_count,
	// seats_per_row, aisle_after and the section columns.
	var id int
	err := a.Pool.QueryRow(r.Context(), `
		INSERT INTO theatre_master
		    (name, rows_count, seats_per_row, aisle_after, section_split_row,
		     front_section, rear_section, first_show_time, cutoff_time, cutoff_next_day,
		     shows_per_day, gap_minutes, start_movie_offset)
		VALUES ($1, $2, $3, $4::int[], $5, $6, $7, $8::time, $9::time, $10, $11, $12, $13)
		RETURNING id`,
		in.Name, in.RowsCount, in.SeatsPerRow, in.AisleAfter, in.SectionSplitRow,
		in.FrontSection, in.RearSection, in.FirstShowTime, in.CutoffTime, in.CutoffNextDay,
		in.ShowsPerDay, in.GapMinutes, in.StartMovieOffset).Scan(&id)
	if hasPgCode(err, "23505") { // name is UNIQUE
		writeError(w, http.StatusConflict, "theatre_exists", "A theatre with this name already exists")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}

	a.refreshSchedule() // create the new theatre's shows straight away

	var seats int
	if err := a.Pool.QueryRow(r.Context(),
		`SELECT count(*) FROM seat_master WHERE theatre_id = $1`, id).Scan(&seats); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, theatreOut{ID: id, Name: in.Name, Seats: seats})
}