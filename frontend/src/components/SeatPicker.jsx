// SeatPicker.jsx: the seat map.
//   green      = free
//   pastel red = booked
//   light gray = your selection
// Click any free seat and the app selects the nearest N seats together.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api } from "../api";
import { findBestSeats, formatDateTime, groupSeats, loadContact, saveContact } from "../utils";
import { ErrorBox, Spinner } from "./Common";
import { useConfig } from "../config";


export default function SeatPicker({ showId, initialCount, onBack, onBooked }) {
  const { minSeats, maxSeats, pollSeconds } = useConfig(); // limits and refresh time come from the database
  const [data, setData] = useState(null);       // { show, seats } from the API
  const [loadError, setLoadError] = useState("");
  const [count, setCount] = useState(initialCount); // how many seats the user wants
  const [selected, setSelected] = useState([]);     // ids of the selected seats
  const [anchorId, setAnchorId] = useState(null);   // the seat the user last clicked
  const [notice, setNotice] = useState("");         // helpful messages above the map
  const [name, setName] = useState(() => loadContact().name);
  const [phone, setPhone] = useState(() => loadContact().phone);
  const [formError, setFormError] = useState("");
  const [submitting, setSubmitting] = useState(false);

  // A ref always holds the latest selection, so the 5-second refresh can read it
  // without being re-created on every click.
  const selectedRef = useRef([]);
  useEffect(() => { selectedRef.current = selected; }, [selected]);

  // Load the seat map. "silent" = a background refresh (don't show errors).
  const load = useCallback(async (silent) => {
    try {
      const d = await api.seatMap(showId);
      setData(d);
      setLoadError("");
      // If someone else took one of OUR selected seats, drop the selection and say so.
      const taken = new Set(d.seats.filter((s) => s.booked).map((s) => s.id));
      if (selectedRef.current.some((id) => taken.has(id))) {
        setSelected([]);
        setNotice("Some of your seats were just booked by someone else. Please pick again.");
      }
    } catch (e) {
      if (!silent) setLoadError(e.message);
    }
  }, [showId]);

  // Load now, then every 5 seconds. The cleanup stops the timer when leaving the screen.
  useEffect(() => {
    load(false);
    const timer = setInterval(() => load(true), pollSeconds * 1000);
    return () => clearInterval(timer);
  }, [load, pollSeconds]);

  // Group seats into sections/rows only when the data changes
  const layout = useMemo(() => (data ? groupSeats(data.seats) : null), [data]);
  const seatById = useMemo(() => new Map((data?.seats ?? []).map((s) => [s.id, s])), [data]);
  const selectedSet = useMemo(() => new Set(selected), [selected]);

  // CSS grid columns: real seat columns are full width, aisle columns are narrow.
  const template = useMemo(() => {
    if (!layout) return "";
    const used = new Set(layout.usedCols);
    const maxCol = layout.usedCols[layout.usedCols.length - 1];
    return Array.from({ length: maxCol }, (_, i) =>
      used.has(i + 1) ? "var(--seat)" : "calc(var(--seat) * 0.45)"
    ).join(" ");
  }, [layout]);

  // The user clicked `seat`: select the best group of n seats around it.
  const choose = useCallback((seat, n) => {
    if (!layout) return;
    setAnchorId(seat.id);
    const best = findBestSeats(layout.sections, seat, n);
    if (!best) {
      setSelected([]);
      setNotice(`There aren't ${n} free seats together near ${seat.label}. Try another spot or fewer seats.`);
      return;
    }
    setNotice("");
    setFormError("");
    setSelected(best.map((s) => s.id));
  }, [layout]);

  // The user changed the seat count (1-4): re-pick around the same seat.
  function changeCount(n) {
    setCount(n);
    const anchor = seatById.get(anchorId);
    if (anchor && !anchor.booked) choose(anchor, n);
    else setSelected([]);
  }

  // Send the booking to the backend.
  async function confirm() {
    setFormError("");
    const cleanName = name.trim();
    if (!cleanName) return setFormError("Please enter your name");
    if (!/^[0-9]{10}$/.test(phone)) return setFormError("Phone number must be exactly 10 digits");

    setSubmitting(true);
    try {
      const booking = await api.book({ showId, name: cleanName, phone, seatIds: selected });
      saveContact(cleanName, phone);
      onBooked(booking);
    } catch (e) {
      setFormError(e.message); // e.g. "Seat(s) A3 were just taken by someone else..."
      if (e.status === 409) {
        setSelected([]); // the seats are gone: clear and refresh the map
        load(true);
      }
    } finally {
      setSubmitting(false);
    }
  }

  if (loadError && !data) return <ErrorBox message={loadError} onRetry={() => load(false)} />;
  if (!data) return <Spinner label="Loading seats…" />;

  const started = data.show.started;
  const labels = selected.map((id) => seatById.get(id)?.label).filter(Boolean);

  return (
    <section>
      <button className="back" onClick={onBack}>← Showtimes</button>
      <h1 className="page-title">{data.show.movie}</h1>
      <p className="page-sub">{data.show.theatre} · {formatDateTime(data.show.startsAt)}</p>

      {/* Seat count chips */}
      <div className="count-line">
        <span>Seats:</span>
        {Array.from({ length: maxSeats - minSeats + 1 }, (_, i) => minSeats + i).map((n) => (
          <button key={n} className={"mini" + (n === count ? " active" : "")} onClick={() => changeCount(n)}>
            {n}
          </button>
        ))}
      </div>

      {started && <div className="notice warn">This show has started, so booking is closed.</div>}
      {!started && !notice && selected.length === 0 && (
        <div className="notice">Tap any green seat. We'll pick {count} seat{count > 1 ? "s" : ""} together for you.</div>
      )}
      {notice && <div className="notice warn">{notice}</div>}

      {/* Legend */}
      <div className="legend">
        <span><i className="dot free" /> Available</span>
        <span><i className="dot booked" /> Booked</span>
        <span><i className="dot picked" /> Your selection</span>
      </div>

      <div className="screen"><span>SCREEN</span></div>

      <div className="map-scroll">
        <div className="map">
          {layout.sections.map((section) => (
            <div className="section" key={section.name}>
              <div className="section-name">{section.name}</div>
              {section.rows.map((row) => (
                <div className="row" key={row.label}>
                  <span className="row-label">{row.label}</span>
                  <div className="row-seats" style={{ gridTemplateColumns: template }}>
                    {row.seats.map((seat) => {
                      const picked = selectedSet.has(seat.id);
                      const cls = seat.booked ? "booked" : picked ? "picked" : "free";
                      return (
                        <button
                          key={seat.id}
                          className={"seat " + cls}
                          style={{ gridColumn: seat.col }}
                          disabled={seat.booked || started}
                          onClick={() => choose(seat, count)}
                          title={seat.label + (seat.booked ? " (booked)" : "")}
                          aria-label={`Seat ${seat.label}, ${seat.booked ? "booked" : picked ? "selected" : "available"}`}
                        >
                          {seat.number}
                        </button>
                      );
                    })}
                  </div>
                  <span className="row-label">{row.label}</span>
                </div>
              ))}
            </div>
          ))}
        </div>
      </div>

      {/* Bottom bar: appears only once seats are selected */}
      {selected.length > 0 && !started && (
        <div className="bookbar">
          <div className="bookbar-inner">
            <div className="bookbar-seats">
              <strong>{labels.join(", ")}</strong>
              <span>{selected.length} seat{selected.length > 1 ? "s" : ""}</span>
            </div>
            <input
              className="input"
              placeholder="Your name"
              value={name}
              maxLength={100}
              onChange={(e) => setName(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && confirm()}
            />
            <input
              className="input"
              placeholder="10-digit phone"
              inputMode="numeric"
              value={phone}
              maxLength={10}
              onChange={(e) => setPhone(e.target.value.replace(/\D/g, ""))} // digits only
              onKeyDown={(e) => e.key === "Enter" && confirm()}
            />
            <button className="primary" onClick={confirm} disabled={submitting}>
              {submitting ? "Booking…" : "Confirm booking"}
            </button>
          </div>
          {formError && <div className="bar-error" role="alert">{formError}</div>}
        </div>
      )}
    </section>
  );
}