// Movies.jsx: the home screen. One card per movie; clicking a card moves on.
import { useEffect, useState } from "react";
import { api } from "../api";
import { formatDuration } from "../utils";
import { ErrorBox, Spinner } from "./Common";

// Each card gets a different gradient so the screen is not flat.
const GRADIENTS = [
  "linear-gradient(145deg, #2d1b5e 0%, #b8416a 100%)",
  "linear-gradient(145deg, #5a3510 0%, #e2a64d 100%)",
  "linear-gradient(145deg, #0f4c5c 0%, #5fb3a1 100%)",
];

export default function Movies({ onPick }) {
  const [movies, setMovies] = useState(null); // null = still loading
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);  // changing this reloads the data

  useEffect(() => {
    let cancelled = false; // ignore the answer if the screen was closed meanwhile
    setError("");
    api
      .movies()
      .then((d) => !cancelled && setMovies(d))
      .catch((e) => !cancelled && setError(e.message));
    return () => { cancelled = true; };
  }, [attempt]);

  if (error) return <ErrorBox message={error} onRetry={() => setAttempt((n) => n + 1)} />;
  if (!movies) return <Spinner label="Loading movies…" />;

  return (
    <section className="centered">
      <h1 className="page-title">Now showing</h1>
      <p className="page-sub">Pick a movie to see theatres and showtimes.</p>
      <div className="movie-grid">
        {movies.map((m, i) => (
          <button
            key={m.id}
            className="movie-card"
            style={{ background: GRADIENTS[i % GRADIENTS.length] }}
            onClick={() => onPick(m)}
          >
            <span className="movie-initial">{m.title[0]}</span>
            <span className="movie-info">
              <span className="movie-title">{m.title}</span>
              <span className="movie-meta">{formatDuration(m.durationMinutes)}</span>
            </span>
          </button>
        ))}
      </div>
    </section>
  );
}