# DECISIONS

## How I used AI
- Used Claude for planning, boilerplate (Dockerfiles, compose) and edge-case brainstorming.
- **Mistake the AI made and I fixed:** the generated Dockerfile used a Go image
  (golang:1.24) that did not match my local Go version in go.mod. The build then failed a second time because the pgx library needed Go 1.25. I fixed it by aligning go.mod and the Dockerfile image to Go 1.25.

## Assumptions and questions


## API design (read side)
- REST under /api. All errors use {"error": {"code", "message"}}: the code is stable for the frontend, the message is human-readable.
- Unknown ids return 404, malformed ids or dates return 400, unexpected failures return a generic 500 (the real error is only logged, never sent to the user).
- "Started" is computed with the database clock (now()), not the client's clock.
- Seat availability comes from a LEFT JOIN on active booking_seats rows, so cancelled seats show as free immediately.
- The seat map returns grid column and section, so the frontend draws any layout from data.
- Known gap: available seat counts are computed per request (fine at this scale).

## Database schema
- Master and settings tables: seat_master (every seat, with its name), status_master (booking
  statuses with a role BOOKED or CANCELLED that the code relies on instead of hard-coded words),
  admin_master (one row: admin details, bcrypt password hash, and settings such as min and max seats
  per booking, days of shows to schedule, how far ahead the admin may schedule, and the seat-map
  refresh time). The frontend reads the public settings from GET /api/config.
- The seat limits live in admin_master, not seat_master: seat_master holds one row per seat, so a
  single global number belongs in the settings table.
- Admin security: POST /api/admin/login checks the password in the database with pgcrypto's
  crypt(). It returns a random token held in memory for 8 hours; every other /api/admin route needs
  it in the X-Admin-Token header (middleware RequireAdmin). The frontend keeps the token in memory
  only and discards it when the user leaves the admin page. Known limits: tokens are lost on
  backend restart, there is no login rate limit, and the password is sent over plain HTTP in this
  local setup (it would need HTTPS in production).
- Admin can add movies and theatres in the UI. Adding a theatre is one INSERT: a trigger creates the
  seats, then the schedule generator is run immediately so its shows appear. Update and remove are
  done with SQL (is_active = false hides an item).
- A new movie only appears in theatres where a show is scheduled for it (Shows tab) or in theatres
  created afterwards, because existing show slots are never rewritten.
- Hard-coded rules that remain: the 10-digit phone rule, and the role names BOOKED and CANCELLED.

## Edge cases and how each is handled
- Testing: test-phase4.ps1 runs 25+ API checks (validation, all-or-nothing, cancel rules,
  freed seats) plus a 50-request race test. Untested via API: cancelling after a show has
  started (cannot create such a booking through the API).

## Incomplete / known issues / with more time
(to fill in)