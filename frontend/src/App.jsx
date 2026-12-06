// App.jsx: the top-level "which screen am I on?" controller.
// No router library is needed: one state value decides what is shown.
import { useEffect, useState } from "react";
import Movies from "./components/Movies";
import Showtimes from "./components/Showtimes";
import Theatres from "./components/Theatres";
import SeatPicker from "./components/SeatPicker";
import Confirmation from "./components/Confirmation";
import MyBookings from "./components/MyBookings";
import Admin from "./components/Admin";
import AdminLogin from "./components/AdminLogin";

export default function App() {
  // screen = { name: "movies" | "showtimes" | "theatres" | "seats" | "done" | "bookings" | "admin", ...data }
  const [screen, setScreen] = useState({ name: "movies" });

  // Admin lock. The backend gives us a TOKEN when the password is right.
  // The token lives only in memory: null = locked. A page refresh locks it again.
  const [adminToken, setAdminToken] = useState(null);
  const [showLogin, setShowLogin] = useState(false); // is the password popup open?

  // AUTO-LOCK: whenever the user is NOT on the admin page, forget the token.
  // (unlock() sets the token and the admin screen in the same step, so this
  // check sees the admin screen and keeps the token.)
  useEffect(() => {
    if (screen.name !== "admin") setAdminToken(null);
  }, [screen.name]);

  // Which top tab is highlighted. The booking flow counts as "Movies",
  // except a seat map opened from the Theatres page, which counts as "Theatres".
  let tab = "movies";
  if (screen.name === "bookings" || screen.name === "admin" || screen.name === "theatres") tab = screen.name;
  if (screen.name === "seats" && screen.from === "theatres") tab = "theatres";

  // Go back to the home page (the movie list) from anywhere
  const goHome = () => setScreen({ name: "movies" });

  // Clicking the Admin button: open the page if unlocked, otherwise ask for the password
  function openAdmin() {
    if (adminToken) setScreen({ name: "admin" });
    else setShowLogin(true);
  }

  // Correct password entered: the backend gave us a token
  function unlock(token) {
    setAdminToken(token);
    setShowLogin(false);
    setScreen({ name: "admin" });
  }

  // The backend says our token is no longer valid (expired, or the server restarted)
  function adminExpired() {
    setAdminToken(null);
    setScreen({ name: "movies" });
    setShowLogin(true); // ask for the password again
  }

  return (
    <div className="app">
      {/* Header: logo on the left, tabs in the centre, admin on the right */}
      <header className="topbar">
        {/* The logo is a button, so clicking it (or pressing Enter on it) goes home */}
        <button className="brand" onClick={goHome} aria-label="ShowBiz home">
          Show<span>Biz</span>
        </button>

        <nav className="tabs">
          <button className={"tab" + (tab === "movies" ? " active" : "")} onClick={goHome}>Movies</button>
          <button className={"tab" + (tab === "theatres" ? " active" : "")} onClick={() => setScreen({ name: "theatres" })}>Theatres</button>
          <button className={"tab" + (tab === "bookings" ? " active" : "")} onClick={() => setScreen({ name: "bookings" })}>My bookings</button>
        </nav>

        {/* Admin stands alone, with a lock that opens when unlocked */}
        <button className={"admin-btn" + (tab === "admin" ? " active" : "")} onClick={openAdmin}>
          <span aria-hidden="true">{adminToken ? "🔓" : "🔒"}</span> Admin
        </button>
      </header>

      <main>
        {screen.name === "movies" && (
          <Movies onPick={(movie) => setScreen({ name: "showtimes", movie })} />
        )}

        {/* Browse by movie: movie -> theatres and times */}
        {screen.name === "showtimes" && (
          <Showtimes
            movie={screen.movie}
            initialDate={screen.date}
            onBack={goHome}
            onPick={(show, count, date) =>
              setScreen({ name: "seats", movie: screen.movie, showId: show.id, count, date })
            }
          />
        )}

        {/* Browse by theatre: theatre -> day -> shows */}
        {screen.name === "theatres" && (
          <Theatres
            initialTheatreId={screen.theatreId}
            initialDate={screen.date}
            onPick={(show, count, date, theatreId) =>
              setScreen({ name: "seats", from: "theatres", showId: show.id, count, date, theatreId })
            }
          />
        )}

        {screen.name === "seats" && (
          <SeatPicker
            key={screen.showId} // a new show = a fresh seat picker
            showId={screen.showId}
            initialCount={screen.count}
            // "Back" returns to wherever the user came from
            onBack={() =>
              screen.from === "theatres"
                ? setScreen({ name: "theatres", theatreId: screen.theatreId, date: screen.date })
                : setScreen({ name: "showtimes", movie: screen.movie, date: screen.date })
            }
            onBooked={(booking) => setScreen({ name: "done", booking })}
          />
        )}

        {screen.name === "done" && (
          <Confirmation
            booking={screen.booking}
            onHome={goHome}
            onMine={() => setScreen({ name: "bookings" })}
          />
        )}

        {screen.name === "bookings" && (
          <MyBookings onBrowse={() => setScreen({ name: "theatres" })} />
        )}

        {/* The admin page only renders when we hold a token (extra guard) */}
        {screen.name === "admin" && adminToken && (
          <Admin token={adminToken} onExpired={adminExpired} />
        )}
      </main>

      {/* The password popup, centred on the screen */}
      {showLogin && <AdminLogin onSuccess={unlock} onClose={() => setShowLogin(false)} />}
    </div>
  );
}