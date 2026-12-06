// Admin.jsx: the admin page. Three tabs:
//   Shows    - add or delete a show
//   Movies   - add a movie
//   Theatres - add a theatre (its seats and shows are created automatically)
// Every call sends the admin token. If the backend says the token is no longer valid,
// onExpired() sends the user back to the password popup.
import { useEffect, useState } from "react";
import { api } from "../api";
import { addDays, formatDuration, formatTime, todayStr } from "../utils";
import { ErrorBox, Spinner } from "./Common";

// ---------------- Shows ----------------
function ShowsPanel({ token, theatres, movies, ok, fail }) {
  const [theatreId, setTheatreId] = useState(String(theatres[0]?.id ?? ""));
  const [movieId, setMovieId] = useState(String(movies[0]?.id ?? ""));
  const [date, setDate] = useState(addDays(todayStr(), 1)); // default: tomorrow
  const [time, setTime] = useState("20:00");
  const [shows, setShows] = useState([]);        // shows of the chosen theatre and day
  const [armedId, setArmedId] = useState(null);  // show waiting for the 2nd delete tap
  const [reloadShows, setReloadShows] = useState(0);

  // Load the shows of the chosen theatre and day
  useEffect(() => {
    if (!theatreId || !date) return;
    let cancelled = false;
    api.shows(theatreId, date).then((d) => !cancelled && setShows(d)).catch(() => !cancelled && setShows([]));
    return () => { cancelled = true; };
  }, [theatreId, date, reloadShows]);

  async function addShow() {
    try {
      const s = await api.createShow(
        { theatreId: Number(theatreId), movieId: Number(movieId), date, time },
        token
      );
      ok(`Added ${s.movie} at ${formatTime(s.startsAt)} in ${s.theatre}.`);
      setReloadShows((n) => n + 1);
    } catch (e) {
      fail(e); // e.g. the overlap message that names the clashing show
    }
  }

  // Two-step delete: first tap arms the button, second tap deletes.
  async function remove(id) {
    if (armedId !== id) { setArmedId(id); return; }
    try {
      await api.deleteShow(id, token);
      ok("Show deleted.");
    } catch (e) {
      fail(e); // e.g. "This show has 2 confirmed booking(s)..."
    }
    setArmedId(null);
    setReloadShows((n) => n + 1);
  }

  if (theatres.length === 0 || movies.length === 0) {
    return <p className="muted">Add at least one theatre and one movie first.</p>;
  }

  return (
    <>
      <div className="admin-form">
        <label>Theatre
          <select className="input" value={theatreId} onChange={(e) => setTheatreId(e.target.value)}>
            {theatres.map((t) => <option key={t.id} value={t.id}>{t.name}</option>)}
          </select>
        </label>
        <label>Movie
          <select className="input" value={movieId} onChange={(e) => setMovieId(e.target.value)}>
            {movies.map((m) => <option key={m.id} value={m.id}>{m.title} ({formatDuration(m.durationMinutes)})</option>)}
          </select>
        </label>
        <label>Date
          <input className="input" type="date" value={date} min={todayStr()} onChange={(e) => setDate(e.target.value)} />
        </label>
        <label>Start time
          <input className="input" type="time" value={time} onChange={(e) => setTime(e.target.value)} />
        </label>
        <button className="primary" onClick={addShow}>Add show</button>
      </div>

      <h2 className="sub-title">Shows on {date}</h2>
      {shows.length === 0 ? (
        <p className="muted">No shows for this theatre on this day.</p>
      ) : (
        <div className="admin-list">
          {shows.map((s) => (
            <div className="admin-row" key={s.id}>
              <div>
                <strong>{formatTime(s.startsAt)} – {formatTime(s.endsAt)}</strong>
                <span className="muted"> · {s.movie} · {s.totalSeats - s.availableSeats} booked</span>
              </div>
              <button
                className={"danger" + (armedId === s.id ? " armed" : "")}
                onClick={() => remove(s.id)}
                onBlur={() => setArmedId(null)}
              >
                {armedId === s.id ? "Tap again to delete" : "Delete"}
              </button>
            </div>
          ))}
        </div>
      )}
    </>
  );
}

// ---------------- Movies ----------------
function MoviesPanel({ token, movies, ok, fail }) {
  const [title, setTitle] = useState("");
  const [minutes, setMinutes] = useState("120");

  async function add() {
    try {
      const m = await api.createMovie({ title, durationMinutes: Number(minutes) }, token);
      setTitle("");
      ok(`Added movie "${m.title}". Use the Shows tab to schedule it in a theatre. New theatres include it automatically.`);
    } catch (e) {
      fail(e);
    }
  }

  return (
    <>
      <div className="admin-form">
        <label>Title
          <input className="input" value={title} maxLength={150} placeholder="Movie title" onChange={(e) => setTitle(e.target.value)} />
        </label>
        <label>Length (minutes)
          <input className="input" type="number" min="1" max="600" value={minutes} onChange={(e) => setMinutes(e.target.value)} />
        </label>
        <button className="primary" onClick={add}>Add movie</button>
      </div>
      <p className="admin-hint">Length: {formatDuration(Number(minutes) || 0)}</p>

      <h2 className="sub-title">Movies now showing</h2>
      <div className="admin-list">
        {movies.map((m) => (
          <div className="admin-row" key={m.id}>
            <strong>{m.title}</strong>
            <span className="muted">{formatDuration(m.durationMinutes)}</span>
          </div>
        ))}
      </div>
    </>
  );
}

// ---------------- Theatres ----------------
function TheatresPanel({ token, theatres, ok, fail }) {
  const [name, setName] = useState("");
  const [rows, setRows] = useState("10");
  const [perRow, setPerRow] = useState("10");
  const [aisles, setAisles] = useState("5");            // e.g. "2,8" = aisles after seats 2 and 8
  const [splitRow, setSplitRow] = useState("");         // blank = one section for all rows
  const [front, setFront] = useState("Main");
  const [rear, setRear] = useState("Main");
  const [firstShow, setFirstShow] = useState("09:00");
  const [lastEnds, setLastEnds] = useState("00:30");
  const [afterMidnight, setAfterMidnight] = useState(true);
  const [perDay, setPerDay] = useState("5");
  const [gap, setGap] = useState("15");

  async function add() {
    // Turn "2, 8" into [2, 8]; reject anything that is not a number
    const aisleList = aisles.split(",").map((s) => s.trim()).filter(Boolean).map(Number);
    if (aisleList.some((n) => !Number.isInteger(n))) {
      fail({ message: "Aisles must be numbers separated by commas, like 2,8" });
      return;
    }
    try {
      const t = await api.createTheatre({
        name,
        rowsCount: Number(rows),
        seatsPerRow: Number(perRow),
        aisleAfter: aisleList,
        sectionSplitRow: splitRow === "" ? null : Number(splitRow),
        frontSection: front,
        rearSection: rear,
        firstShowTime: firstShow,
        cutoffTime: lastEnds,
        cutoffNextDay: afterMidnight,
        showsPerDay: Number(perDay),
        gapMinutes: Number(gap),
        startMovieOffset: 0,
      }, token);
      setName("");
      ok(`Added ${t.name} with ${t.seats} seats. Its shows have been created.`);
    } catch (e) {
      fail(e);
    }
  }

  return (
    <>
      <div className="admin-form">
        <label className="span-all">Theatre name
          <input className="input" value={name} maxLength={100} placeholder="Theatre name" onChange={(e) => setName(e.target.value)} />
        </label>
        <label>Rows (A, B, C ...)
          <input className="input" type="number" min="1" max="26" value={rows} onChange={(e) => setRows(e.target.value)} />
        </label>
        <label>Seats per row
          <input className="input" type="number" min="1" max="40" value={perRow} onChange={(e) => setPerRow(e.target.value)} />
        </label>
        <label>Aisles after seat no.
          <input className="input" value={aisles} placeholder="e.g. 2,8 (blank = none)" onChange={(e) => setAisles(e.target.value)} />
        </label>
        <label>Split sections after row no.
          <input className="input" type="number" min="1" value={splitRow} placeholder="blank = none" onChange={(e) => setSplitRow(e.target.value)} />
        </label>
        <label>Front section name
          <input className="input" value={front} maxLength={40} onChange={(e) => setFront(e.target.value)} />
        </label>
        <label>Rear section name
          <input className="input" value={rear} maxLength={40} onChange={(e) => setRear(e.target.value)} />
        </label>
        <label>First show starts at
          <input className="input" type="time" value={firstShow} onChange={(e) => setFirstShow(e.target.value)} />
        </label>
        <label>Last show must end by
          <input className="input" type="time" value={lastEnds} onChange={(e) => setLastEnds(e.target.value)} />
        </label>
        <label className="check">
          <input type="checkbox" checked={afterMidnight} onChange={(e) => setAfterMidnight(e.target.checked)} />
          That time is after midnight
        </label>
        <label>Shows per day
          <input className="input" type="number" min="1" max="10" value={perDay} onChange={(e) => setPerDay(e.target.value)} />
        </label>
        <label>Gap between shows (min)
          <input className="input" type="number" min="0" max="120" value={gap} onChange={(e) => setGap(e.target.value)} />
        </label>
        <button className="primary" onClick={add}>Add theatre</button>
      </div>
      <p className="admin-hint">This creates {(Number(rows) || 0) * (Number(perRow) || 0)} seats automatically.</p>

      <h2 className="sub-title">Theatres</h2>
      <div className="admin-list">
        {theatres.map((t) => (
          <div className="admin-row" key={t.id}>
            <strong>{t.name}</strong>
            <span className="muted">{t.seats} seats</span>
          </div>
        ))}
      </div>
    </>
  );
}

// ---------------- The page ----------------
export default function Admin({ token, onExpired }) {
  const [tab, setTab] = useState("shows");
  const [theatres, setTheatres] = useState(null);
  const [movies, setMovies] = useState(null);
  const [loadError, setLoadError] = useState("");
  const [reload, setReload] = useState(0);
  const [message, setMessage] = useState(""); // success message
  const [error, setError] = useState("");     // error message

  // Load the theatre and movie lists (again after every successful change)
  useEffect(() => {
    let cancelled = false;
    Promise.all([api.theatres(), api.movies()])
      .then(([t, m]) => {
        if (cancelled) return;
        setTheatres(t);
        setMovies(m);
      })
      .catch((e) => !cancelled && setLoadError(e.message));
    return () => { cancelled = true; };
  }, [reload]);

  // Shared handlers passed to the three panels
  function ok(text) {
    setError("");
    setMessage(text);
    setReload((n) => n + 1);
  }
  function fail(e) {
    if (e.code === "admin_required") { onExpired(); return; } // token expired: ask for the password again
    setMessage("");
    setError(e.message);
  }
  function switchTab(name) {
    setTab(name);
    setMessage("");
    setError("");
  }

  if (loadError) return <ErrorBox message={loadError} />;
  if (!theatres || !movies) return <Spinner label="Loading admin…" />;

  return (
    <section className="admin-wrap">
      <h1 className="page-title">Admin</h1>
      <p className="page-sub">Manage shows, movies and theatres.</p>

      <div className="subtabs">
        {[["shows", "Shows"], ["movies", "Movies"], ["theatres", "Theatres"]].map(([key, label]) => (
          <button key={key} className={"subtab" + (tab === key ? " active" : "")} onClick={() => switchTab(key)}>
            {label}
          </button>
        ))}
      </div>

      {message && <div className="notice ok">{message}</div>}
      {error && <div className="notice warn" role="alert">{error}</div>}

      {tab === "shows" && <ShowsPanel token={token} theatres={theatres} movies={movies} ok={ok} fail={fail} />}
      {tab === "movies" && <MoviesPanel token={token} movies={movies} ok={ok} fail={fail} />}
      {tab === "theatres" && <TheatresPanel token={token} theatres={theatres} ok={ok} fail={fail} />}
    </section>
  );
}