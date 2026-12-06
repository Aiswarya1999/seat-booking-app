// Theatres.jsx: browse by THEATRE instead of by movie.
// Pick a theatre (click a tile OR search by name), pick a day, see its whole schedule,
// click a show to choose seats.
import { useEffect, useMemo, useRef, useState } from "react";
import { api } from "../api";
import { useConfig } from "../config";
import { addDays, dayLabel, formatDuration, formatTime, todayStr } from "../utils";
import { ErrorBox, Spinner } from "./Common";

// ---------- The search box with a dropdown ----------
// Type to filter by name. Click a result, or use the arrow keys and Enter.
function TheatreSearch({ theatres, selectedId, onSelect }) {
  const selected = theatres.find((t) => t.id === selectedId);
  const [text, setText] = useState("");        // what the user has typed
  const [open, setOpen] = useState(false);     // is the dropdown open?
  const [highlight, setHighlight] = useState(0); // which result is highlighted
  const boxRef = useRef(null);

  // Theatres whose name contains the typed text (all of them when the box is empty)
  const matches = useMemo(() => {
    const q = text.trim().toLowerCase();
    return q ? theatres.filter((t) => t.name.toLowerCase().includes(q)) : theatres;
  }, [text, theatres]);

  // Clicking anywhere outside the search box closes the dropdown
  useEffect(() => {
    function onDocClick(e) {
      if (boxRef.current && !boxRef.current.contains(e.target)) {
        setOpen(false);
        setText("");
      }
    }
    document.addEventListener("mousedown", onDocClick);
    return () => document.removeEventListener("mousedown", onDocClick);
  }, []);

  function choose(t) {
    onSelect(t.id);
    setText("");
    setOpen(false);
  }

  // Keyboard support: arrows move, Enter picks, Escape closes
  function onKeyDown(e) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setOpen(true);
      setHighlight((h) => Math.min(h + 1, matches.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setHighlight((h) => Math.max(h - 1, 0));
    } else if (e.key === "Enter") {
      if (open && matches[highlight]) choose(matches[highlight]);
    } else if (e.key === "Escape") {
      setOpen(false);
      setText("");
    }
  }

  return (
    <div className="search" ref={boxRef}>
      <input
        className="input search-input"
        placeholder={selected ? `Search theatres… (showing ${selected.name})` : "Search theatres…"}
        value={text}
        onChange={(e) => { setText(e.target.value); setOpen(true); setHighlight(0); }}
        onFocus={() => setOpen(true)}
        onKeyDown={onKeyDown}
        role="combobox"
        aria-expanded={open}
        aria-label="Search theatres"
        autoComplete="off"
      />
      <button className="search-toggle" tabIndex={-1} aria-label="Show all theatres" onClick={() => setOpen((o) => !o)}>
        ▾
      </button>

      {open && (
        <ul className="search-list" role="listbox">
          {matches.length === 0 ? (
            <li className="search-empty">No theatre found</li>
          ) : (
            matches.map((t, i) => (
              <li
                key={t.id}
                role="option"
                aria-selected={t.id === selectedId}
                className={"search-item" + (i === highlight ? " hl" : "") + (t.id === selectedId ? " sel" : "")}
                // onMouseDown (not onClick) so the choice happens before the input loses focus
                onMouseDown={(e) => { e.preventDefault(); choose(t); }}
                onMouseEnter={() => setHighlight(i)}
              >
                <span>{t.name}</span>
                <small>{t.seats} seats</small>
              </li>
            ))
          )}
        </ul>
      )}
    </div>
  );
}

// ---------- The page ----------
// initialTheatreId and initialDate let the "Back" button from the seat map
// return to exactly the theatre and day the user was looking at.
export default function Theatres({ initialTheatreId, initialDate, onPick }) {
  const { minSeats, maxSeats } = useConfig(); // seat limits come from the database

  const [theatres, setTheatres] = useState(null);           // list of theatres (null = loading)
  const [theatreId, setTheatreId] = useState(initialTheatreId || null);
  const [date, setDate] = useState(initialDate || todayStr());
  const [shows, setShows] = useState(null);                 // shows of the chosen theatre and day
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);                // changing this reloads the data
  const [pending, setPending] = useState(null);             // show waiting for a seat count

  // The seven date chips: today + the next 6 days
  const days = useMemo(() => Array.from({ length: 7 }, (_, i) => addDays(todayStr(), i)), []);

  // 1. Load the theatres once (and select the first one if none is chosen yet)
  useEffect(() => {
    let cancelled = false; // ignore the answer if the screen was closed meanwhile
    setError("");
    api
      .theatres()
      .then((t) => {
        if (cancelled) return;
        setTheatres(t);
        setTheatreId((current) => current ?? t[0]?.id ?? null);
      })
      .catch((e) => !cancelled && setError(e.message));
    return () => { cancelled = true; };
  }, [attempt]);

  // 2. Load the shows whenever the theatre or the day changes
  useEffect(() => {
    if (!theatreId) return;
    let cancelled = false;
    setShows(null);
    api
      .shows(theatreId, date)
      .then((d) => !cancelled && setShows(d))
      .catch((e) => !cancelled && setError(e.message));
    return () => { cancelled = true; };
  }, [theatreId, date, attempt]);

  // Escape closes the seat-count popup
  useEffect(() => {
    if (!pending) return;
    const onKey = (e) => e.key === "Escape" && setPending(null);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [pending]);

  const theatreName = theatres?.find((t) => t.id === theatreId)?.name ?? "";

  if (error && !theatres) return <ErrorBox message={error} onRetry={() => setAttempt((n) => n + 1)} />;
  if (!theatres) return <Spinner label="Loading theatres…" />;

  return (
    <section className="centered">
      <h1 className="page-title">Theatres</h1>
      <p className="page-sub">Choose a theatre to see everything playing there.</p>

      {/* Search by name (an alternative to clicking a tile) */}
      <TheatreSearch theatres={theatres} selectedId={theatreId} onSelect={setTheatreId} />

      {/* One tile per theatre; the selected one is highlighted */}
      <div className="theatre-pick">
        {theatres.map((t) => (
          <button
            key={t.id}
            className={"theatre-tile" + (t.id === theatreId ? " active" : "")}
            onClick={() => setTheatreId(t.id)}
          >
            <strong>{t.name}</strong>
            <small>{t.seats} seats</small>
          </button>
        ))}
      </div>

      {/* Date chips */}
      <div className="chips center">
        {days.map((d) => {
          const l = dayLabel(d);
          return (
            <button key={d} className={"chip" + (d === date ? " active" : "")} onClick={() => setDate(d)}>
              <span>{l.weekday}</span>
              <strong>{l.day}</strong>
            </button>
          );
        })}
      </div>

      {error && <ErrorBox message={error} onRetry={() => setAttempt((n) => n + 1)} />}
      {!error && !shows && <Spinner label="Loading shows…" />}

      {shows && shows.length === 0 && <p className="muted">No shows at {theatreName} on this day.</p>}

      {/* The day's schedule: one row per show */}
      {shows && shows.length > 0 && (
        <div className="show-list">
          {shows.map((s) => {
            const soldOut = s.availableSeats === 0;
            const closed = s.started || soldOut;
            const low = !closed && s.availableSeats <= 10;
            return (
              <button
                key={s.id}
                className={"show-row" + (closed ? " closed" : "")}
                disabled={closed}
                onClick={() => setPending(s)}
              >
                <span className="show-time">
                  <strong>{formatTime(s.startsAt)}</strong>
                  <small>to {formatTime(s.endsAt)}</small>
                </span>
                <span className="show-movie">
                  <strong>{s.movie}</strong>
                  <small>{formatDuration(s.durationMinutes)}</small>
                </span>
                <span className={"show-seats" + (low ? " low" : "") + (closed ? " none" : "")}>
                  {s.started ? "Started" : soldOut ? "Sold out" : `${s.availableSeats} seats left`}
                </span>
              </button>
            );
          })}
        </div>
      )}

      {/* "How many seats?" popup: the buttons run from the minimum to the maximum in the database */}
      {pending && (
        <div className="overlay" onClick={() => setPending(null)}>
          <div className="modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="Number of seats">
            <h3>How many seats?</h3>
            <p className="muted">
              {pending.movie} · {theatreName} · {formatTime(pending.startsAt)}
            </p>
            <div className="count-row">
              {Array.from({ length: maxSeats - minSeats + 1 }, (_, i) => minSeats + i).map((n) => (
                <button
                  key={n}
                  className="count-btn"
                  disabled={n > pending.availableSeats}
                  onClick={() => onPick(pending, n, date, theatreId)}
                >
                  {n}
                </button>
              ))}
            </div>
          </div>
        </div>
      )}
    </section>
  );
}