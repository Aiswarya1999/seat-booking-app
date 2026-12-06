-- 001_schema.sql: creates all tables, functions, constraints and indexes.

-- btree_gist lets us use "=" on a normal column inside an exclusion constraint.
-- We need it to forbid overlapping shows in the same theatre (see below).
CREATE EXTENSION IF NOT EXISTS btree_gist;

-- pgcrypto gives us crypt() and gen_salt(), used to store the admin password as a hash.
CREATE EXTENSION IF NOT EXISTS pgcrypto;


-- ADMIN MASTER: the admin's details and the app's settings. EXACTLY ONE ROW (id is always 1).
-- Change a setting with plain SQL, for example:
--   UPDATE admin_master SET max_seats_per_booking = 6 WHERE id = 1;
CREATE TABLE admin_master (
    id            INT  PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    username      TEXT NOT NULL DEFAULT 'admin',
    display_name  TEXT NOT NULL DEFAULT 'Administrator',
    -- The password is stored as a bcrypt HASH. The real password is never saved.
    password_hash TEXT NOT NULL,

    -- Settings
    min_seats_per_booking INT NOT NULL DEFAULT 1  CHECK (min_seats_per_booking >= 1),
    max_seats_per_booking INT NOT NULL DEFAULT 4  CHECK (max_seats_per_booking BETWEEN 1 AND 20),
    schedule_days_ahead   INT NOT NULL DEFAULT 7  CHECK (schedule_days_ahead BETWEEN 1 AND 60),   -- how many days of shows the backend creates
    show_max_days_ahead   INT NOT NULL DEFAULT 90 CHECK (show_max_days_ahead BETWEEN 1 AND 365),  -- how far ahead an admin may schedule a show
    seat_poll_seconds     INT NOT NULL DEFAULT 5  CHECK (seat_poll_seconds BETWEEN 1 AND 60),     -- how often the seat map refreshes

    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (max_seats_per_booking >= min_seats_per_booking)
);

-- STATUS MASTER: the statuses a booking can have.
-- "role" tells the code what each status MEANS, so the code never hard-codes the words:
--   BOOKED    = a live booking (seats are held)
--   CANCELLED = a cancelled booking (seats are freed)
-- You can rename the label (what users see) with plain SQL.
CREATE TABLE status_master (
    code       TEXT PRIMARY KEY CHECK (code ~ '^[A-Z_]{2,30}$'),
    label      TEXT NOT NULL CHECK (char_length(label) BETWEEN 1 AND 40),
    role       TEXT NOT NULL UNIQUE CHECK (role IN ('BOOKED', 'CANCELLED')),
    sort_order INT  NOT NULL DEFAULT 0
);


-- MOVIE MASTER: one row per movie.
-- is_active = false hides the movie and stops new shows for it (soft remove).
CREATE TABLE movie_master (
    id               SERIAL PRIMARY KEY,
    title            TEXT    NOT NULL UNIQUE CHECK (char_length(title) BETWEEN 1 AND 150),
    duration_minutes INT     NOT NULL CHECK (duration_minutes BETWEEN 1 AND 600),
    is_active        BOOLEAN NOT NULL DEFAULT true
);

-- THEATRE MASTER: one row per theatre. Each theatre has exactly one screen.
-- It holds the theatre's seat layout AND its daily show timetable.
CREATE TABLE theatre_master (
    id   SERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE CHECK (char_length(name) BETWEEN 1 AND 100),

    -- ---- Seat layout (seats are generated automatically on INSERT, see trigger below) ----
    rows_count        INT  NOT NULL DEFAULT 10 CHECK (rows_count BETWEEN 1 AND 26),     -- rows A, B, C ...
    seats_per_row     INT  NOT NULL DEFAULT 10 CHECK (seats_per_row BETWEEN 1 AND 40),
    -- Aisles: '{5}' puts an aisle after seat 5. '{2,8}' puts aisles after seats 2 and 8.
    aisle_after       INT[] NOT NULL DEFAULT '{}',
    -- Rows 1..section_split_row belong to front_section, the rest to rear_section.
    -- NULL means every row belongs to front_section.
    section_split_row INT  CHECK (section_split_row IS NULL OR section_split_row >= 1),
    front_section     TEXT NOT NULL DEFAULT 'Main',
    rear_section      TEXT NOT NULL DEFAULT 'Main',

    -- ---- Daily timetable (used by the backend's schedule generator) ----
    first_show_time    TIME    NOT NULL DEFAULT '09:00',  -- first show starts at this local time
    cutoff_time        TIME    NOT NULL DEFAULT '00:00',  -- no show may END after this time
    cutoff_next_day    BOOLEAN NOT NULL DEFAULT true,     -- true = the cutoff is after midnight (next day)
    shows_per_day      INT     NOT NULL DEFAULT 5  CHECK (shows_per_day BETWEEN 1 AND 10),
    gap_minutes        INT     NOT NULL DEFAULT 15 CHECK (gap_minutes BETWEEN 0 AND 120),
    -- Which movie plays first (0 = first active movie, 1 = second, ...). Movies then rotate.
    start_movie_offset INT     NOT NULL DEFAULT 0  CHECK (start_movie_offset >= 0),

    is_active BOOLEAN NOT NULL DEFAULT true
);

-- SEAT MASTER: every seat of every theatre
-- seat_name is the seat's NAME (e.g. "A5"). grid_col is the seat's VISUAL column on screen.
-- Aisles are simply skipped column numbers, so the frontend can draw any layout.
CREATE TABLE seat_master (
    id          SERIAL PRIMARY KEY,
    theatre_id  INT  NOT NULL REFERENCES theatre_master(id) ON DELETE CASCADE,
    seat_name   TEXT NOT NULL,
    row_label   TEXT NOT NULL,
    seat_number INT  NOT NULL CHECK (seat_number > 0),
    grid_col    INT  NOT NULL CHECK (grid_col > 0),
    section     TEXT NOT NULL,
    UNIQUE (theatre_id, seat_name),               -- no two seats with the same name
    UNIQUE (theatre_id, row_label, seat_number),  -- the same seat cannot be defined twice
    UNIQUE (theatre_id, row_label, grid_col)      -- two seats cannot sit in the same visual spot
);

-- Creates all seats of one theatre from its layout columns in theatre_master.
-- Example: rows_count 10, seats_per_row 10, aisle_after '{5}' -> 100 seats with a gap after seat 5.
CREATE FUNCTION generate_seats_for_theatre(p_theatre_id INT) RETURNS void AS $$
DECLARE
    t   theatre_master%ROWTYPE;  -- a variable holding the theatre's row
    r   INT;                     -- row number 1..rows_count
    n   INT;                     -- seat number 1..seats_per_row
    col INT;                     -- visual grid column
BEGIN
    SELECT * INTO t FROM theatre_master WHERE id = p_theatre_id;
    IF NOT FOUND THEN RETURN; END IF;

    -- Safety: never create seats twice for the same theatre
    IF EXISTS (SELECT 1 FROM seat_master WHERE theatre_id = p_theatre_id) THEN RETURN; END IF;

    FOR r IN 1..t.rows_count LOOP
        FOR n IN 1..t.seats_per_row LOOP
            -- visual column = seat number + number of aisles that lie before this seat
            col := n + (SELECT count(*) FROM unnest(t.aisle_after) AS a WHERE a < n);

            INSERT INTO seat_master (theatre_id, seat_name, row_label, seat_number, grid_col, section)
            VALUES (
                p_theatre_id,
                chr(64 + r) || n::text,   -- row 1, seat 5 -> 'A5'
                chr(64 + r),              -- 1 -> 'A', 2 -> 'B', ...
                n,
                col,
                CASE WHEN t.section_split_row IS NOT NULL AND r > t.section_split_row
                     THEN t.rear_section ELSE t.front_section END
            );
        END LOOP;
    END LOOP;
END;
$$ LANGUAGE plpgsql;

-- Trigger: whenever a row is INSERTed into theatre_master, its seats are created automatically.
CREATE FUNCTION theatre_master_after_insert() RETURNS trigger AS $$
BEGIN
    PERFORM generate_seats_for_theatre(NEW.id);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER theatre_master_seats
    AFTER INSERT ON theatre_master
    FOR EACH ROW EXECUTE FUNCTION theatre_master_after_insert();


-- A show: one movie at one time in one theatre.
CREATE TABLE shows (
    id         SERIAL PRIMARY KEY,
    theatre_id INT         NOT NULL REFERENCES theatre_master(id) ON DELETE CASCADE,
    movie_id   INT         NOT NULL REFERENCES movie_master(id)   ON DELETE CASCADE,
    -- TIMESTAMPTZ stores an exact moment in time (UTC internally),
    -- which avoids timezone confusion.
    starts_at  TIMESTAMPTZ NOT NULL,
    ends_at    TIMESTAMPTZ NOT NULL,
    CHECK (ends_at > starts_at),

    -- Needed so the schedule generator can safely re-run (ON CONFLICT DO NOTHING)
    UNIQUE (theatre_id, starts_at),

    -- Exclusion constraint: in the same theatre (theatre_id WITH =),
    -- two shows may not have overlapping time ranges (WITH &&).
    -- The database enforces this, so even two admins clicking at the same
    -- moment cannot create overlapping shows.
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
    -- The status must exist in status_master (the code supplies the BOOKED one on insert)
    status        TEXT NOT NULL REFERENCES status_master(code),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    cancelled_at  TIMESTAMPTZ
);

-- The seats inside a booking (one row per seat).
-- show_id is stored here too, so the database can enforce "one seat, one show".
CREATE TABLE booking_seats (
    id         SERIAL PRIMARY KEY,
    booking_id INT NOT NULL REFERENCES bookings(id)    ON DELETE CASCADE,
    show_id    INT NOT NULL REFERENCES shows(id)       ON DELETE CASCADE,
    seat_id    INT NOT NULL REFERENCES seat_master(id),
    -- active = true while the booking is confirmed.
    -- Cancelling sets it to false, which frees the seat but keeps the history.
    active     BOOLEAN NOT NULL DEFAULT true
);

-- THE KEY SAFETY NET AGAINST DOUBLE-BOOKING:
-- A partial unique index. For any show, a seat may appear only ONCE among
-- rows where active = true. If two users book the same seat at the same
-- moment, PostgreSQL lets one succeed and rejects the other.
CREATE UNIQUE INDEX uniq_active_seat_per_show
    ON booking_seats (show_id, seat_id)
    WHERE active;

-- Indexes for the lookups we will run often:
CREATE INDEX idx_bookings_phone      ON bookings (phone);           -- "my bookings" by phone
CREATE INDEX idx_booking_seats_book  ON booking_seats (booking_id); -- seats of a booking
CREATE INDEX idx_bookings_show       ON bookings (show_id);         -- bookings of a show