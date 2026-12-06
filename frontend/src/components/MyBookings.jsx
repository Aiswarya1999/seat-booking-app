// MyBookings.jsx: look up bookings by phone number and cancel them.
// The phone number is asked in a centred popup. The search runs by itself
// as soon as the 10th digit is typed (no Search button).
import { useEffect, useRef, useState } from "react";
import { api } from "../api";
import { formatDateTime } from "../utils";
import { ErrorBox, Spinner } from "./Common";

// ---------- The phone popup ----------
function PhonePrompt({ onSubmit, onClose }) {
  const [value, setValue] = useState("");   // digits typed so far
  const [error, setError] = useState("");
  const inputRef = useRef(null);

  // Put the cursor in the box as soon as the popup opens
  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  // Escape closes the popup
  useEffect(() => {
    const onKey = (e) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  // Runs on every keystroke: keep digits only, and search the moment we have 10
  function handleChange(e) {
    const digits = e.target.value.replace(/\D/g, "");
    setValue(digits);
    setError("");
    if (digits.length === 10) onSubmit(digits);
  }

  // Pressing Enter too early gives a clear message
  function handleEnter() {
    if (value.length !== 10) setError("Phone number must be exactly 10 digits");
    else onSubmit(value);
  }

  return (
    // Clicking the dark background closes the popup
    <div className="overlay" onClick={onClose}>
      {/* stopPropagation: clicks INSIDE the box must not close it */}
      <div className="modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="Find my bookings">
        <div className="lock-icon" aria-hidden="true">📱</div>
        <h3>Find your bookings</h3>
        <p className="muted">Enter the phone number you booked with.</p>

        <input
          ref={inputRef}
          className="input phone-input"
          placeholder="10-digit phone number"
          inputMode="numeric"
          maxLength={10}
          value={value}
          onChange={handleChange}
          onKeyDown={(e) => e.key === "Enter" && handleEnter()}
          autoComplete="off"
        />

        {error && <p className="modal-error" role="alert">{error}</p>}

        <div className="login-actions">
          <button className="ghost" onClick={onClose}>Cancel</button>
        </div>
      </div>
    </div>
  );
}

// ---------- The page ----------
// onBrowse: App passes a function that opens the Theatres page
export default function MyBookings({ onBrowse }) {
  const [phone, setPhone] = useState("");       // the number we are showing bookings for ("" = none yet)
  const [asking, setAsking] = useState(true);   // is the popup open? (yes when the page opens)
  const [list, setList] = useState(null);       // null = nothing loaded yet
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [armedId, setArmedId] = useState(null); // booking waiting for the 2nd "confirm cancel" tap
  const [cancelError, setCancelError] = useState("");
  const [reload, setReload] = useState(0);      // changing this reloads the list

  // The popup gave us a valid 10-digit number
  function submitPhone(digits) {
    setList(null);
    setError("");
    setCancelError("");
    setArmedId(null);
    setPhone(digits);
    setAsking(false);
  }

  // Load the bookings whenever the number changes (or after a cancel)
  useEffect(() => {
    if (!phone) return;
    let cancelled = false;
    setLoading(true);
    setError("");
    api
      .bookingsByPhone(phone)
      .then((d) => !cancelled && setList(d))
      .catch((e) => !cancelled && setError(e.message))
      .finally(() => !cancelled && setLoading(false));
    return () => { cancelled = true; };
  }, [phone, reload]);

  // Two-step cancel without a pop-up: first tap arms the button, second tap cancels.
  async function cancel(b) {
    if (armedId !== b.id) { setArmedId(b.id); return; }
    setCancelError("");
    try {
      await api.cancel(b.id, phone);
    } catch (e) {
      setCancelError(e.message);
    }
    setArmedId(null);
    setReload((n) => n + 1); // refresh the list either way
  }

  return (
    <section className="bookings-page">
      <div className="bookings-head">
        <h1 className="page-title">My bookings</h1>
        <p className="page-sub">Your tickets, all in one place.</p>
      </div>

      {/* No number yet (popup was closed): friendly empty state */}
      {!phone && (
        <div className="empty-state">
          <p>Enter your phone number to see your bookings.</p>
          <div className="empty-actions">
            <button className="primary" onClick={() => setAsking(true)}>Enter phone number</button>
            <button className="ghost" onClick={onBrowse}>Browse theatres</button>
          </div>
        </div>
      )}

      {/* A number is set: show who we are looking up, with two actions */}
      {phone && (
        <div className="bookings-toolbar">
          <span>Showing bookings for <strong>{phone}</strong></span>
          <div className="toolbar-actions">
            <button className="ghost" onClick={() => setAsking(true)}>Change number</button>
            <button className="ghost" onClick={onBrowse}>Browse theatres</button>
          </div>
        </div>
      )}

      {loading && <Spinner label="Looking up bookings…" />}
      {error && <ErrorBox message={error} onRetry={() => setReload((n) => n + 1)} />}
      {cancelError && <div className="notice warn">{cancelError}</div>}

      {/* A number was searched but nothing was found */}
      {phone && list && list.length === 0 && !loading && (
        <div className="empty-state">
          <p>No bookings found for this number.</p>
          <div className="empty-actions">
            <button className="primary" onClick={onBrowse}>Browse theatres</button>
          </div>
        </div>
      )}

      {list && list.map((b) => (
        <div className={"booking-card" + (b.isCancelled ? " cancelled" : "")} key={b.id}>
          <div className="booking-top">
            <div>
              <h3>{b.movie}</h3>
              <p className="muted">{b.theatre} · {formatDateTime(b.startsAt)}</p>
            </div>
            <span className={"badge " + (b.isCancelled ? "cancelled" : "confirmed")}>{b.statusLabel}</span>
          </div>
          <div className="ticket-seats">
            {b.seats.map((s) => <span key={s}>{s}</span>)}
          </div>
          <div className="booking-bottom">
            <span className="muted">Booking #{b.id} · {b.customerName}</span>
            {b.canCancel && (
              <button
                className={"danger" + (armedId === b.id ? " armed" : "")}
                onClick={() => cancel(b)}
                onBlur={() => setArmedId(null)}
              >
                {armedId === b.id ? "Tap again to confirm" : "Cancel booking"}
              </button>
            )}
          </div>
        </div>
      ))}

      {/* The phone popup, centred on the screen */}
      {asking && <PhonePrompt onSubmit={submitPhone} onClose={() => setAsking(false)} />}
    </section>
  );
}