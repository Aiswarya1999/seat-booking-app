-- 002_seed.sql: movies, theatres and seat layouts.
-- Two movies. Durations are in minutes:
--   Doomsday      = 2h 38m = 158 minutes
--   Dune - Part 3 = 2h 05m = 125 minutes
INSERT INTO movies (title, duration_minutes) VALUES
    ('Doomsday',      158),
    ('Dune - Part 3', 125);

INSERT INTO theatres (name) VALUES
    ('PVR'),
    ('Inox'),
    ('Cinepolis');

-- Seats: every theatre has 10 rows (A-J) x 10 seats = 100 seats.
-- r = row number 1..10  (chr(64 + r) turns 1 into 'A', 2 into 'B', ...)
-- n = seat number 1..10
INSERT INTO seats (theatre_id, row_label, seat_number, grid_col, section)
SELECT
    t.id,
    chr(64 + r),
    n,

    -- grid_col: the seat's column on the visual grid. Skipped numbers = aisles.
    CASE t.name
        -- PVR: one solid block, no aisle                  -> columns 1..10
        WHEN 'PVR' THEN n
        -- Inox: centre aisle (5 + gap + 5)                -> 1..5, then 7..11
        WHEN 'Inox' THEN CASE WHEN n <= 5 THEN n ELSE n + 1 END
        -- Cinepolis: side blocks (2 + gap + 6 + gap + 2)  -> 1..2, 4..9, 11..12
        WHEN 'Cinepolis' THEN CASE WHEN n <= 2 THEN n
                                   WHEN n <= 8 THEN n + 1
                                   ELSE n + 2 END
    END,

    -- section: used to draw a gap between groups of rows
    CASE t.name
        WHEN 'PVR'       THEN 'Main'
        WHEN 'Inox'      THEN CASE WHEN r <= 5 THEN 'Front'  ELSE 'Rear'    END
        WHEN 'Cinepolis' THEN CASE WHEN r <= 6 THEN 'Stalls' ELSE 'Balcony' END
    END
FROM theatres t, generate_series(1, 10) AS r, generate_series(1, 10) AS n;