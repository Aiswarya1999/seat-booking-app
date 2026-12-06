# DECISIONS

This document explains how I approached the theatre seat booking assignment: what I assumed, how the database is designed, which edge cases I handled and how, what is incomplete, and how I used AI.

**Stack:** Go (Chi, pgx) backend, React (Vite) frontend, PostgreSQL 16, Docker Compose. One command starts everything: `docker compose up --build`.

---

## a) Questions I had and the assumptions I made

I could not wait for answers to every question, so I wrote down the assumption I made for each one. Any of them is a one-line change.

| # | Question | Assumption I made | Where it lives |
|---|---|---|---|
| 1 | Run times were given as "2.38 hours" and "2.05 hours". Decimal hours or hours and minutes? | Hours and minutes: **2h 38m (158 min)** and **2h 05m (125 min)**. | `movie_master` (seed) |
| 2 | The requested last-show end times (around 12 am and 2 am) cannot be hit exactly with fixed movie lengths, strict A/B alternation and 15-minute gaps. | I treat the end time as a **cutoff**, not a target. The timetable fills shows until the next one would end after the cutoff, or until the daily limit is reached. | `schedule.go`, `theatre_master.cutoff_time` |
| 3 | How many shows per day? | **5 per theatre** (requirement said 4 to 5). With 5 shows, the last show ends around 8:39 pm to 9:31 pm, well before the cutoffs. | `theatre_master.shows_per_day` |
| 4 | Do all theatres have the same seat count? | Yes: **100 seats (rows A to J, 10 per row)**, as required. Only the visual layout differs (solid block, centre aisle, side blocks with sections). | `theatre_master`, seat trigger |
| 5 | Which timezone are show times in? | **Asia/Kolkata**, configurable with `THEATRE_TZ`. Times are stored as `TIMESTAMPTZ`. | `docker-compose.yml`, `main.go` |
| 6 | How long ahead are shows scheduled? | Today plus the next **6 days**. The backend re-checks every minute, and the window moves forward on restart. | `schedule.go` |
| 7 | Can a user cancel after the show has started? | **No.** Cancelling is blocked once a show starts, and booking is blocked too. | `bookings.go` |
| 8 | Cancel a whole booking or single seats? | **Whole booking only.** Simpler, and it keeps the "all-or-nothing" rule consistent. | `bookings.go` |
| 9 | How do we know who owns a booking without login? | The **phone number** is the proof of ownership. Cancelling needs the booking's phone number. | `bookings.go` |
| 10 | Is the seat limit per booking or per person? | **Per booking: minimum 1, maximum 4.** Nothing stops the same phone number making several bookings. | `bookings.go` |
| 11 | What is a valid phone number? | **Exactly 10 digits**, enforced in the database, the API and the UI. | `001_schema.sql`, `bookings.go`, React inputs |
| 12 | Can the admin edit a show? | **No, only create and delete.** Editing could move a show that people already booked. Deleting is refused if the show has confirmed bookings or has started. | `admin.go` |
| 13 | What if the admin adds a show that overlaps a generated one? | The admin's show wins. The scheduler skips any slot that conflicts, so it can never crash on restart. | `schedule.go` |
| 14 | Should the admin page be protected? | The assignment says it can be open, so the API is open. I added a **front-end password popup** (password `admin`) that re-locks when the admin page is left. It is a convenience gate, not security. | `App.jsx`, `AdminLogin.jsx` |
| 15 | Should theatres and movies be hard-coded? | **No.** They live in `theatre_master` and `movie_master` and can be added, updated and removed with SQL. | `001_schema.sql`, `002_seed.sql` |

---

## b) Database schema and why

### Tables

```
theatre_master 1 --- n seats
theatre_master 1 --- n shows n --- 1 movie_master
shows          1 --- n bookings 1 --- n booking_seats n --- 1 seats
shows          1 --- n booking_seats   (show_id is repeated on purpose)
```

| Table | Purpose |
|---|---|
| `movie_master` | Movies: `title`, `duration_minutes`, `is_active`. |
| `theatre_master` | Theatres: name, **seat layout** (`rows_count`, `seats_per_row`, `aisle_after`, sections), **timetable** (`first_show_time`, `cutoff_time`, `shows_per_day`, `gap_minutes`, `start_movie_offset`), `is_active`. |
| `seats` | The fixed seat layout per theatre. `row_label` + `seat_number` is the seat name (A5). `grid_col` is the visual column, so aisles are just skipped numbers. `section` groups rows (Stalls, Balcony). |
| `shows` | One movie at one time in one theatre (`starts_at`, `ends_at` as `TIMESTAMPTZ`). |
| `bookings` | One customer's booking: name, phone, `status` (`CONFIRMED` or `CANCELLED`), timestamps. |
| `booking_seats` | One row per seat in a booking, with an `active` flag. |

### Why the master tables hold layout and timetable

A new theatre needs one `INSERT`. A **trigger** (`generate_seats_for_theatre`) creates its seats from `rows_count`, `seats_per_row` and `aisle_after`, and the backend creates its shows from the timetable columns. Renaming or removing something is a SQL statement, not a code change. `is_active = false` is a soft remove: the item disappears from the app, no new shows are created, and existing bookings stay valid.

### The constraints that matter most

| Constraint | What it enforces |
|---|---|
| `UNIQUE INDEX uniq_active_seat_per_show ON booking_seats (show_id, seat_id) WHERE active` | **A seat can be actively booked once per show.** This is the core double-booking guarantee. It is a partial index, so cancelled rows (`active = false`) are ignored and the seat becomes bookable again while history is kept. |
| `EXCLUDE USING gist (theatre_id WITH =, tstzrange(starts_at, ends_at) WITH &&)` (`no_overlapping_shows`) | No two shows overlap in the same theatre (one screen). Enforced by the database, so two admins acting at the same instant cannot both succeed. |
| `CHECK (phone ~ '^[0-9]{10}$')` | Phone is exactly 10 digits, even if API validation has a bug. |
| `CHECK (status IN ('CONFIRMED','CANCELLED'))`, `CHECK (ends_at > starts_at)`, name and number range checks | Basic sanity. |
| `UNIQUE (theatre_id, row_label, seat_number)` and `UNIQUE (theatre_id, row_label, grid_col)` | No duplicate seats and no two seats in the same visual spot. |
| `UNIQUE (theatre_id, starts_at)` on shows | One show per start time per theatre. |
| Foreign keys with `ON DELETE CASCADE` | No orphan rows. |

Indexes: besides the unique indexes above, `bookings(phone)` for the "my bookings" lookup, `booking_seats(booking_id)` and `bookings(show_id)`.

### Design choices explained

- **`show_id` is repeated in `booking_seats`.** The unique index must cover `(show_id, seat_id)`, and an index cannot span two tables. Repeating `show_id` lets the database enforce "one seat, one show" itself. The cost is a small redundancy protected by foreign keys.
- **Cancelling sets `active = false` instead of deleting.** History is kept, and the partial index frees the seat immediately.
- **`TIMESTAMPTZ` everywhere.** It stores an exact moment, and display in local time is done in code.
- **Seats are rows, not computed.** Storing every seat makes the seat map, the "belongs to this theatre" check and the unique index simple.
- **Migrations:** a small custom runner (`migrate.go`) applies embedded `.sql` files in order, each inside one transaction, and records them in `schema_migrations`. It is idempotent. I chose it over a library to keep dependencies small and the logic easy to explain.

---

## c) Edge cases and how each is handled

### Concurrency (the most important part)

| Edge case | How it is handled |
|---|---|
| Two users book the same seat at the same moment | The partial unique index decides the winner. The loser's insert fails with PostgreSQL error `23505`, and the API returns **409 `seat_taken`** naming the seats. |
| Overlapping multi-seat bookings (A wants A1 to A3, B wants A3 and A4) | The booking row and **all** its seats are inserted in **one transaction**. If any seat conflicts, the whole transaction rolls back, so **B gets no partial booking**. |
| Deadlocks from opposite seat order | Seat ids are **sorted before insert**, so every request touches seats in the same order. Deadlock or serialization errors that still occur map to **409 `conflict_retry`**. |
| Two cancels of the same booking at once | The booking row is locked with `SELECT ... FOR UPDATE`. The second request waits, sees `CANCELLED`, and gets **409 `already_cancelled`**. |
| Booking while someone cancels | Cancelling sets `active = false` inside a transaction. A booking relies on the unique index, so a freed seat can be booked right after, and a double booking is impossible. |
| Double-click on "Confirm booking" | The button is disabled while the request is in flight. |
| Stale seat map in the browser | The map refreshes every 5 seconds. If seats I selected are taken meanwhile, the selection is cleared with a message. A 409 on confirm clears the selection and refreshes the map. |
| Two admins create overlapping shows | The exclusion constraint is the final guarantee. The API checks first for a friendly message that names the clashing show. |
| Admin deletes a show while someone books it | Delete locks the show row with `FOR UPDATE` and counts confirmed bookings after the lock. |

**Proof:** `cmd/racetest` fires 50 simultaneous booking requests for one seat. The expected and observed result is exactly one `201` and 49 `409`s. It also confirms the database ends with exactly one booking for the racing phone number, which shows the rollback leaves nothing behind.

### Input validation (backend)

No seats, more than 4 seats, duplicate seats, a seat that belongs to another theatre, unknown show, empty or over-long name, phone that is not exactly 10 digits, malformed JSON, wrong field types, unknown JSON fields, and bodies over 1 MB. Each returns a specific error code and a readable message. The error format is always `{"error":{"code":"...","message":"..."}}`.

### Shows and time

| Edge case | How it is handled |
|---|---|
| Booking a show that already started | **409 `show_started`**, decided by the **database clock** (`now()`), not the client's clock. |
| Cancelling after the show started | Blocked (assumption 7), 409. |
| Admin creates a show in the past, or more than 90 days ahead | 400 `show_in_past`, 400 `date_too_far` (checked with the DB clock). |
| Overlapping shows, or shows closer than the theatre's minimum gap | 409 `show_overlap` with the clashing show named. The gap rule is checked by the API. True overlap is also blocked by the database. |
| Admin deletes a show with confirmed bookings, or one that has started | 409 `show_has_bookings` or `show_started`. Customers' bookings are never silently destroyed. |
| Timezones | Stored as `TIMESTAMPTZ`; scheduling and display use `THEATRE_TZ`. |
| Show with no seats left | Shown as "Sold out" and disabled. |
| Unknown or inactive theatre or movie | 404, and inactive items are hidden from the lists. |

### Cancellation and lookup

Unknown booking (404), already cancelled (409), wrong phone number (403), a phone number with no bookings (200 with an empty list and a friendly empty state), and freed seats reappear as available immediately.

### System and infrastructure

- **Backend starts before the database:** compose waits for the database healthcheck (`service_healthy`) and the Go code also retries the connection up to 10 times.
- **Seed runs twice:** migrations are recorded and skipped, and schedule inserts use `ON CONFLICT DO NOTHING`.
- **Partial failure mid-booking:** one transaction, so everything rolls back.
- **Raw errors:** unexpected errors are logged, and the user only sees a generic message.
- **Network failure in the browser:** the API layer turns it into "Cannot reach the server", and screens show a "Try again" button.
- **An admin show that overlaps a generated slot:** the scheduler uses `ON CONFLICT DO NOTHING` with no target, so it skips the slot instead of failing and refusing to start.

### UI decisions

- Flow: movie, then theatre and time, then number of seats (1 to 4), then the seat map. A second path (a Theatres tab) goes theatre, day, show.
- The seat map is drawn from data (`grid_col` and `section`), so any layout works with no frontend change. Aisles are narrow empty grid columns.
- Clicking a seat selects the **nearest N free seats side by side in one row** and never across an aisle. Colours: green is free, pastel red is booked, light gray is my selection.
- Two-tap confirmation (instead of browser pop-ups) for cancelling a booking and deleting a show.
- "My bookings" asks for the phone number in a popup and searches automatically at the 10th digit.
- The Admin button has a lock. The password popup appears when it is locked, and it locks again whenever the admin page is left.

---

## d) What is incomplete, known issues, and what I would do with more time

**Not built**

- **Temporary seat hold (the bonus).** My plan: a `seat_holds` table with `expires_at`, the unique rule extended to cover holds, expiry filtered at query time using `now()` so abandoned holds release themselves, and a "Confirm" step that converts a hold into a booking.
- **Automated tests beyond scripts.** The API checks are PowerShell scripts (`test-phase4.ps1`, `test-phase5.ps1`) and the concurrency check is a Go program. There are no Go unit tests and no browser tests.

**Known issues and limits**

1. **Admin security is front-end only.** The password popup is a convenience gate. The admin API endpoints stay open, as the assignment allows. Real protection would be server-side auth.
2. **Phone numbers are not secret.** Anyone who knows a number can view or cancel that person's bookings.
3. **No idempotency key.** A double-click that reaches the server twice for different seats could create two bookings. The UI disables the button to prevent it.
4. **Cancelling after a show starts cannot be tested through the API**, because no booking can be created for a started show.
5. **Changing a theatre's layout later does not regenerate seats.** Seats are created once, when the theatre is inserted.
6. **Existing shows are never rewritten.** After changing timings or movies, the future unbooked shows must be deleted so the scheduler can recreate them.
7. **A show deleted by an admin returns** at the next schedule refresh if it falls inside the generated window.
8. **A booking made at the exact moment its show is deleted** gets a generic 500 instead of a friendly message (rare race).
9. **The minimum gap between shows is checked by the API only**, not by the database.
10. **Migrations 001 and 002 were edited when I moved to the master tables**, so the database was reset. In a live system this would be a new numbered migration.
11. **The migration runner has no lock**, so it assumes one backend instance.
12. **The "How many seats?" popup is duplicated** in `Showtimes.jsx` and `Theatres.jsx`. I would extract one shared component.
13. **The seat map polls every 5 seconds** instead of using websockets, the frontend runs the Vite dev server instead of a production build, CORS allows any origin, and there is no browser back-button support (the app has its own back buttons).

**With more time I would:** build the seat hold, add idempotency keys, add server-side admin auth, add Go unit tests for the booking logic and browser tests for the seat picker, move to websockets or server-sent events for live seat updates, serve a production frontend build behind nginx, and add a proper admin UI for the master tables.

---

## e) How I used AI

I used Claude as a pair programmer and teacher. It helped me plan the work, brainstorm edge cases, generate boilerplate (Dockerfiles, compose, SQL, Go handlers, React components, test scripts) and debug errors. I made the product decisions (phone rules, seat limits, movies, theatre timings, the click-based UI, the admin lock, the master tables), reviewed the code, ran everything myself and fixed the problems that came up. I can explain every part of the design and the code.

**Things the AI got wrong, and what I did about them**

1. **Go version mismatch (the main example).** The generated `backend/Dockerfile` used the `golang:1.24` image. My PC has a newer Go, so `go mod init` wrote a newer version into `go.mod`, and `docker compose up --build` failed with `go.mod requires go >= 1.27.4`. I lowered the `go` line, and then the build failed again because the `pgx` version needed Go 1.25. I fixed it by aligning `go.mod` (`go 1.25.0`) with the Docker image (`golang:1.25-alpine`). The lesson: an image version has to match both `go.mod` and the libraries' requirements.
2. **The first version of the show scheduler could crash on restart.** It used `ON CONFLICT (theatre_id, starts_at) DO NOTHING`, which only covers one kind of conflict. When I designed the admin feature, I realised that an admin-created show overlapping a generated slot would trigger the exclusion constraint on the next restart, and the backend would refuse to start. I changed it to `ON CONFLICT DO NOTHING` with no target, so any conflicting slot is skipped.
3. **Impossible schedule constraints.** My requirements for last-show end times could not be met with fixed movie lengths, strict alternation and 15-minute gaps. Rather than silently producing nonsense, I treated the end time as a cutoff and documented it (assumption 2).
4. **Pasting problems I caught while testing.** Several fixes were my own copy and paste mistakes with AI-generated code: an extra closing brace in a Go file, Go code pasted into a PowerShell test script, and a React file cut off mid-paste. Reading the error messages and comparing the files fixed each one. I now check the last lines of a file after pasting.

**What I verified myself:** that the race test gives one `201` and the rest `409`; that a multi-seat conflict leaves no partial booking; that cancelling frees seats immediately; that restarting does not duplicate seed data or shows; and that adding a theatre or movie with SQL appears in the app within a minute.