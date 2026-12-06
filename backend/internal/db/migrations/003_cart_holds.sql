-- 003_cart_holds.sql: seat holds for the checkout cart 
-- New settings
ALTER TABLE admin_master
    ADD COLUMN hold_minutes   INT NOT NULL DEFAULT 5  CHECK (hold_minutes BETWEEN 1 AND 60),   -- how long seats are held
    ADD COLUMN max_cart_seats INT NOT NULL DEFAULT 12 CHECK (max_cart_seats BETWEEN 1 AND 100); -- most seats in one checkout

-- One row per held seat. session_id identifies the customer's checkout (a random id made by the browser).
-- All holds of one checkout share the same expires_at.
CREATE TABLE seat_holds (
    id         SERIAL PRIMARY KEY,
    session_id TEXT        NOT NULL CHECK (session_id ~ '^[A-Za-z0-9-]{16,64}$'),
    show_id    INT         NOT NULL REFERENCES shows(id)       ON DELETE CASCADE,
    seat_id    INT         NOT NULL REFERENCES seat_master(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- A seat in a show can be held by ONE checkout at a time. An expired row is taken over
    -- by the next customer (see ON CONFLICT in cart.go) or deleted by the background job.
    UNIQUE (show_id, seat_id)
);

CREATE INDEX idx_seat_holds_session ON seat_holds (session_id);  -- load one customer's cart
CREATE INDEX idx_seat_holds_expires ON seat_holds (expires_at);  -- find expired holds quickly