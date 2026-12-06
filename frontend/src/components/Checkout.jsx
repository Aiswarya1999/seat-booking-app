// Checkout.jsx: the checkout page. It lists every show in the cart (all in ONE theatre),
// shows the hold countdown, and collects name + phone to confirm all the bookings at once.
// Nothing is pre-filled: name and phone always start empty and are never remembered.
import { useEffect, useRef, useState } from "react";
import { api } from "../api";
import { useConfig } from "../config";
import { formatCountdown, formatDateTime } from "../utils";

// sessionId, cart, secondsLeft : from App (the cart comes from the server)
// onCartChange(c)  : give App a fresh cart
// onRefreshCart()  : ask App to reload the cart
// onBooked(list)   : all bookings were created
// onBrowse()       : go to the movie list
// onAddMore()      : open the Theatres page for the cart's theatre
// onChangeSeats(i) : open the seat map of one show in the cart
export default function Checkout({
  sessionId, cart, secondsLeft, onCartChange, onRefreshCart,
  onBooked, onBrowse, onAddMore, onChangeSeats,
}) {
  const { holdMinutes, maxCartSeats } = useConfig();

  const [name, setName] = useState("");            // ALWAYS starts empty
  const [phone, setPhone] = useState("");          // ALWAYS starts empty
  const [error, setError] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [armedClear, setArmedClear] = useState(false); // "Clear checkout" waiting for the 2nd tap
  const [busyShow, setBusyShow] = useState(null);      // show being removed
  const nameRef = useRef(null);

  const empty = cart.totalSeats === 0;

  // Put the cursor in the name box when there is something to check out
  useEffect(() => {
    if (!empty) nameRef.current?.focus();
  }, [empty]);

  // ---- Empty checkout ----
  if (empty) {
    return (
      <section className="checkout">
        <div className="checkout-head">
          <h1 className="page-title">Checkout</h1>
        </div>
        <div className="empty-state">
          <p>Your checkout is empty. Pick a movie and add your seats first.</p>
          <div className="empty-actions">
            <button className="primary" onClick={onBrowse}>Browse movies</button>
          </div>
        </div>
      </section>
    );
  }

  // Remove ONE show from the checkout (releases its seats)
  async function removeShow(item) {
    setBusyShow(item.showId);
    setError("");
    try {
      onCartChange(await api.setCartShow({ sessionId, showId: item.showId, seatIds: [] }));
    } catch (e) {
      setError(e.message);
    } finally {
      setBusyShow(null);
    }
  }

  // Clear the whole checkout. Two taps, so it is never done by accident.
  async function clearAll() {
    if (!armedClear) { setArmedClear(true); return; }
    setArmedClear(false);
    setError("");
    try {
      onCartChange(await api.clearCart(sessionId));
    } catch (e) {
      setError(e.message);
    }
  }

  // Confirm: the server turns ALL held seats into bookings in one go
  async function confirm() {
    if (submitting) return; // ignore double-clicks
    setError("");

    const cleanName = name.trim();
    if (!cleanName) return setError("Please enter your name");
    if (!/^[0-9]{10}$/.test(phone)) return setError("Phone number must be exactly 10 digits");

    setSubmitting(true);
    try {
      const res = await api.checkoutCart({ sessionId, name: cleanName, phone });
      onBooked(res.bookings);
    } catch (e) {
      setError(e.message);
      // The cart changed on the server (hold ended, seats taken...): reload it
      if (e.status === 409) onRefreshCart();
    } finally {
      setSubmitting(false);
    }
  }

  // Width of the countdown bar
  const pct = Math.max(0, Math.min(100, (secondsLeft / (holdMinutes * 60)) * 100));
  const urgent = secondsLeft <= 60;

  return (
    <section className="checkout">
      <div className="checkout-head">
        <h1 className="page-title">Checkout</h1>
        <p className="page-sub">{cart.theatre}</p>
      </div>

      {/* The hold countdown */}
      <div className={"hold-bar" + (urgent ? " urgent" : "")} role="timer">
        <div className="hold-text">
          <span>Your seats are held for</span>
          <strong>{formatCountdown(secondsLeft)}</strong>
        </div>
        <div className="hold-track"><div className="hold-fill" style={{ width: pct + "%" }} /></div>
        <small>Confirm before the timer ends, or the seats are released automatically.</small>
      </div>

      {/* One card per show */}
      {cart.items.map((item) => (
        <div className="checkout-card cart-item" key={item.showId}>
          <div className="cart-item-top">
            <div>
              <h2>{item.movie}</h2>
              <p className="muted">{formatDateTime(item.startsAt)}</p>
            </div>
            <span className="muted">{item.seats.length} seat{item.seats.length > 1 ? "s" : ""}</span>
          </div>
          <div className="ticket-seats">
            {item.seats.map((s) => <span key={s.id}>{s.label}</span>)}
          </div>
          <div className="cart-item-actions">
            <button className="ghost" onClick={() => onChangeSeats(item)}>Change seats</button>
            <button className="danger" onClick={() => removeShow(item)} disabled={busyShow === item.showId}>
              {busyShow === item.showId ? "Removing…" : "Remove"}
            </button>
          </div>
        </div>
      ))}

      <div className="cart-footer">
        <div className="total-line">
          <span>Total tickets</span>
          <strong>{cart.totalSeats} <small className="muted">of {maxCartSeats} allowed</small></strong>
        </div>
        <div className="cart-footer-actions">
          <button className="ghost" onClick={onAddMore}>+ Add more from {cart.theatre}</button>
          <button className={"danger" + (armedClear ? " armed" : "")} onClick={clearAll} onBlur={() => setArmedClear(false)}>
            {armedClear ? "Tap again to clear" : "Clear checkout"}
          </button>
        </div>
      </div>

      {/* The customer's details */}
      <div className="checkout-card">
        <label className="field">Name
          <input
            ref={nameRef}
            className="input"
            placeholder="Your name"
            value={name}
            maxLength={100}
            autoComplete="off"
            onChange={(e) => { setName(e.target.value); setError(""); }}
            onKeyDown={(e) => e.key === "Enter" && confirm()}
          />
        </label>
        <label className="field">Phone number
          <input
            className="input"
            placeholder="10-digit phone number"
            inputMode="numeric"
            value={phone}
            maxLength={10}
            autoComplete="off"
            onChange={(e) => { setPhone(e.target.value.replace(/\D/g, "")); setError(""); }} // digits only
            onKeyDown={(e) => e.key === "Enter" && confirm()}
          />
        </label>

        {error && <div className="notice warn" role="alert">{error}</div>}

        <button className="primary full" onClick={confirm} disabled={submitting}>
          {submitting ? "Booking…" : `Confirm booking (${cart.totalSeats} ticket${cart.totalSeats > 1 ? "s" : ""})`}
        </button>
      </div>
    </section>
  );
}