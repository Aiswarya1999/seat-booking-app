// Confirmation.jsx: shown after a successful checkout.
// A checkout can contain several shows, so it receives a LIST of bookings (one per show).
import { formatDateTime } from "../utils";

export default function Confirmation({ bookings, onHome, onMine }) {
  const totalSeats = bookings.reduce((n, b) => n + b.seats.length, 0);
  const ids = bookings.map((b) => "#" + b.id).join(", ");

  return (
    <section className="confirm">
      <div className="tick">✓</div>
      <h1 className="page-title">{bookings.length > 1 ? "Bookings confirmed" : "Booking confirmed"}</h1>
      <p className="page-sub">
        {totalSeats} ticket{totalSeats > 1 ? "s" : ""} · Booking {ids}
      </p>

      {bookings.map((b) => (
        <div className="ticket" key={b.id}>
          <h2>{b.movie}</h2>
          <p>{b.theatre}</p>
          <p>{formatDateTime(b.startsAt)}</p>
          <div className="ticket-seats">
            {b.seats.map((s) => (
              <span key={s}>{s}</span>
            ))}
          </div>
          <p className="muted">{b.customerName} · {b.phone}</p>
        </div>
      ))}

      <div className="confirm-actions">
        <button className="primary" onClick={onHome}>Book more</button>
        <button className="ghost" onClick={onMine}>My bookings</button>
      </div>
    </section>
  );
}