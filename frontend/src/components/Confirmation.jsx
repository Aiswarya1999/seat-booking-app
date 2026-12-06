// Confirmation.jsx: shown right after a successful booking.
import { formatDateTime } from "../utils";

export default function Confirmation({ booking, onHome, onMine }) {
  return (
    <section className="confirm">
      <div className="tick">✓</div>
      <h1 className="page-title">Booking confirmed</h1>
      <p className="page-sub">Booking #{booking.id}</p>

      <div className="ticket">
        <h2>{booking.movie}</h2>
        <p>{booking.theatre}</p>
        <p>{formatDateTime(booking.startsAt)}</p>
        <div className="ticket-seats">
          {booking.seats.map((s) => (
            <span key={s}>{s}</span>
          ))}
        </div>
        <p className="muted">{booking.customerName} · {booking.phone}</p>
      </div>

      <div className="confirm-actions">
        <button className="primary" onClick={onHome}>Book more</button>
        <button className="ghost" onClick={onMine}>My bookings</button>
      </div>
    </section>
  );
}