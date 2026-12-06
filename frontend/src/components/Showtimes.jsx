// Showtimes.jsx: theatres and showtimes for one movie.
// Clicking a time opens a popup asking "how many seats?" (1 to 4).
import { useEffect, useMemo, useState } from "react";
import { api } from "../api";
import { addDays, dayLabel, formatTime, todayStr } from "../utils";
import { ErrorBox, Spinner } from "./Common";
import { useConfig } from "../config";



export default function Showtimes({ movie, initialDate, onBack, onPick }) {
  const { minSeats, maxSeats } = useConfig(); // seat limits come from the database
  const [date, setDate] = useState(initialDate || todayStr());
  const [groups, setGroups] = useState(null); // [{ theatre, shows }]
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  const [pending, setPending] = useState(null); // { show, theatre } waiting for a seat count

  // The seven date chips: today + the next 6 days
  const days = useMemo(() => Array.from({ length: 7 }, (_, i) => addDays(todayStr(), i)), []);

  // Load every theatre's shows for the chosen day (all three requests in parallel)
  useEffect(() => {
    let cancelled = false;
    setGroups(null);
    setError("");
    (async () => {
      try {
        const theatres = await api.theatres();
        const lists = await Promise.all(theatres.map((t) => api.shows(t.id, date)));
        if (cancelled) return;
        setGroups(
          theatres.map((t, i) => ({
            theatre: t,
            // keep only this movie's shows
            shows: lists[i].filter((s) => s.movie === movie.title),
          }))
        );
      } catch (e) {
        if (!cancelled) setError(e.message);
      }
    })();
    return () => { cancelled = true; };
  }, [date, movie.title, attempt]);

  // Escape closes the popup
  useEffect(() => {
    if (!pending) return;
    const onKey = (e) => e.key === "Escape" && setPending(null);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [pending]);

  return (
    <section>
      <button className="back" onClick={onBack}>← All movies</button>
      <h1 className="page-title">{movie.title}</h1>

      {/* Date chips */}
      <div className="chips" role="tablist">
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
      {!error && !groups && <Spinner label="Loading showtimes…" />}

      {groups && groups.map(({ theatre, shows }) => (
        <div className="theatre-card" key={theatre.id}>
          <h2>{theatre.name}</h2>
          {shows.length === 0 ? (
            <p className="muted">No shows of this movie on this day.</p>
          ) : (
            <div className="time-row">
              {shows.map((s) => {
                const soldOut = s.availableSeats === 0;
                const closed = s.started || soldOut;
                const low = !closed && s.availableSeats <= 10;
                return (
                  <button
                    key={s.id}
                    className={"time-btn" + (closed ? " closed" : "") + (low ? " low" : "")}
                    disabled={closed}
                    onClick={() => setPending({ show: s, theatre })}
                  >
                    <strong>{formatTime(s.startsAt)}</strong>
                    <small>{s.started ? "Started" : soldOut ? "Sold out" : `${s.availableSeats} left`}</small>
                  </button>
                );
              })}
            </div>
          )}
        </div>
      ))}

      {/* "How many seats?" popup */}
      {pending && (
        <div className="overlay" onClick={() => setPending(null)}>
          <div className="modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="Number of seats">
            <h3>How many seats?</h3>
            <p className="muted">
              {movie.title} · {pending.theatre.name} · {formatTime(pending.show.startsAt)}
            </p>
            <div className="count-row">
              {Array.from({ length: maxSeats - minSeats + 1 }, (_, i) => minSeats + i).map((n) => (
                <button
                  key={n}
                  className="count-btn"
                  disabled={n > pending.show.availableSeats}
                  onClick={() => onPick(pending.show, n, date)}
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