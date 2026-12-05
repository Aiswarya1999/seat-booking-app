-- 001_schema.sql: creates all tables, constraints and indexes.
-- We need it to forbid overlapping shows in the same theatre (see below).
CREATE EXTENSION IF NOT EXISTS btree_gist;

-- A theatre. Each theatre has exactly one screen (hall), so no "screens" table.
CREATE TABLE theatres (
    id   SERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);

-- The fixed seat layout of each theatre. Layouts differ per theatre.
-- row_label + seat_number is the seat's NAME (e.g. "A5").
-- grid_col is the seat's VISUAL column on screen. Aisles are simply skipped column numbers, so the frontend can draw any layout without hard-coding it.
-- section groups rows visually (e.g. 'Stalls' / 'Balcony').
CREATE TABLE seats (
    id          SERIAL PRIMARY KEY,
    theatre_id  INT  NOT NULL REFERENCES theatres(id) ON DELETE CASCADE,
    row_label   TEXT NOT NULL,
    seat_number INT  NOT NULL CHECK (seat_number > 0),
    grid_col    INT  NOT NULL CHECK (grid_col > 0),
    section     TEXT NOT NULL,
    -- The same seat cannot be defined twice in one theatre
    UNIQUE (theatre_id, row_label, seat_number),
    -- Two seats cannot sit in the same visual spot
    UNIQUE (theatre_id, row_label, grid_col)
);

-- The movies being shown. duration_minutes is used to work out when a show ends.
CREATE TABLE movies (
    id               SERIAL PRIMARY KEY,
    title            TEXT NOT NULL UNIQUE,
    duration_minutes INT  NOT NULL CHECK (duration_minutes > 0)
);

-- A show: one movie at one time in one theatre.
CREATE TABLE shows (
    id         SERIAL PRIMARY KEY,
    theatre_id INT         NOT NULL REFERENCES theatres(id) ON DELETE CASCADE,
    movie_id   INT         NOT NULL REFERENCES movies(id),
    -- TIMESTAMPTZ stores an exact moment in time (UTC internally),
    -- which avoids timezone confusion.
    starts_at  TIMESTAMPTZ NOT NULL,
    ends_at    TIMESTAMPTZ NOT NULL,
    CHECK (ends_at > starts_at),

    -- Needed so the schedule generator can safely re-run (ON CONFLICT DO NOTHING)
    UNIQUE (theatre_id, starts_at),

    -- Exclusion constraint: in the same theatre (theatre_id WITH =), two shows may not have overlapping time ranges (WITH &&).
    -- The database enforces this, so even two admins clicking at the same moment cannot create overlapping shows.
    CONSTRAINT no_overlapping_shows
        EXCLUDE USING gist (
            theatre_id WITH =,
            tstzrange(starts_at, ends_at) WITH &&
        )
);

-- A booking made by one customer (no login, so name + phone only).
CREATE TABLE bookings (
    id            SERIAL PRIMARY KEY,
    show_id       INT  NOT NULL REFERENCES shows(id) ON DELETE CASCADE,
    customer_name TEXT NOT NULL CHECK (char_length(customer_name) BETWEEN 1 AND 100),
    -- Phone must be EXACTLY 10 digits. The database enforces this even if
    -- the API validation has a bug.
    phone         TEXT NOT NULL CHECK (phone ~ '^[0-9]{10}$'),
    status        TEXT NOT NULL DEFAULT 'CONFIRMED'
                  CHECK (status IN ('CONFIRMED', 'CANCELLED')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    cancelled_at  TIMESTAMPTZ
);

-- The seats inside a booking (one row per seat).
-- show_id is stored here too, so the database can enforce "one seat, one show".
CREATE TABLE booking_seats (
    id         SERIAL PRIMARY KEY,
    booking_id INT NOT NULL REFERENCES bookings(id) ON DELETE CASCADE,
    show_id    INT NOT NULL REFERENCES shows(id)    ON DELETE CASCADE,
    seat_id    INT NOT NULL REFERENCES seats(id),
    -- active = true while the booking is confirmed.
    -- Cancelling sets it to false, which frees the seat but keeps the history.
    active     BOOLEAN NOT NULL DEFAULT true
);

-- THE KEY SAFETY NET AGAINST DOUBLE-BOOKING:
-- A partial unique index. For any show, a seat may appear only ONCE among rows where active = true. 
-- If two users book the same seat at the same moment, PostgreSQL lets one succeed and rejects the other.
CREATE UNIQUE INDEX uniq_active_seat_per_show
    ON booking_seats (show_id, seat_id)
    WHERE active;

-- Indexes for the lookups we will run often:
CREATE INDEX idx_bookings_phone      ON bookings (phone);           -- "my bookings" by phone
CREATE INDEX idx_booking_seats_book  ON booking_seats (booking_id); -- seats of a booking
CREATE INDEX idx_bookings_show       ON bookings (show_id);         -- bookings of a show