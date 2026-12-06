-- 002_seed.sql: the starting data. After the app is running, change this data
-- with plain SQL (see the cookbook), not by editing this file.

-- Booking statuses. The "role" is what the code relies on.
INSERT INTO status_master (code, label, role, sort_order) VALUES
    ('CONFIRMED', 'Confirmed', 'BOOKED',    1),
    ('CANCELLED', 'Cancelled', 'CANCELLED', 2);

-- The admin and the app settings (all other columns use their defaults).
-- The password is stored as a bcrypt hash made by crypt(): the starting password is "admin".
INSERT INTO admin_master (username, display_name, password_hash)
VALUES ('admin', 'Administrator', crypt('admin', gen_salt('bf')));

-- Movies. Durations are in minutes:
--   Doomsday      = 2h 38m = 158 minutes
--   Dune - Part 3 = 2h 05m = 125 minutes
INSERT INTO movie_master (title, duration_minutes) VALUES
    ('Doomsday',      158),
    ('Dune - Part 3', 125);

-- Theatres. The trigger creates each theatre's seats automatically from these columns.
--   PVR:       solid block, no aisle                 (like sample image 3)
--   Inox:      aisle after seat 5, front/rear rows   (like sample image 2)
--   Cinepolis: aisles after seats 2 and 8, stalls/balcony (like sample image 1)
INSERT INTO theatre_master
    (name, rows_count, seats_per_row, aisle_after, section_split_row, front_section, rear_section,
     first_show_time, cutoff_time, cutoff_next_day, shows_per_day, gap_minutes, start_movie_offset)
VALUES
    ('PVR',       10, 10, '{}',    NULL, 'Main',   'Main',    '07:35', '00:35', true, 5, 15, 0),
    ('Inox',      10, 10, '{5}',   5,    'Front',  'Rear',    '09:00', '02:00', true, 5, 15, 1),
    ('Cinepolis', 10, 10, '{2,8}', 6,    'Stalls', 'Balcony', '08:00', '00:30', true, 5, 15, 0);