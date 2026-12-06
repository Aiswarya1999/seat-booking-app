// App.jsx: the top-level "which screen am I on?" controller.
// No router library is needed: one state value decides what is shown.
//
// It also owns the CHECKOUT CART. The server is the source of truth (the seats are held in the
// database); App keeps a copy, restores it after a page refresh, and runs the countdown.
import { useCallback, useEffect, useState } from "react";
import { api } from "./api";
import { getSessionId } from "./session";
import { formatCountdown } from "./utils";
import Movies from "./components/Movies";
import Showtimes from "./components/Showtimes";
import Theatres from "./components/Theatres";
import SeatPicker from "./components/SeatPicker";
import Checkout from "./components/Checkout";
import Confirmation from "./components/Confirmation";
import MyBookings from "./components/MyBookings";
import Admin from "./components/Admin";
import AdminLogin from "./components/AdminLogin";

const EMPTY_CART = { theatreId: 0, theatre: "", totalSeats: 0, secondsLeft: 0, items: [] };

// Counts the hold timer down once per second. The server tells us how many seconds are left
// (measured by the DATABASE clock); we count down from that on this computer.
// Every time a fresh cart arrives, the countdown re-syncs with the server.
function useCountdown(cart, onExpire) {
  const [left, setLeft] = useState(0);

  useEffect(() => {
    if (cart.totalSeats === 0) { setLeft(0); return; }
    const end = Date.now() + cart.secondsLeft * 1000; // when the hold ends, on THIS computer's clock
    const tick = () => {
      const s = Math.max(0, Math.ceil((end - Date.now()) / 1000));
      setLeft(s);
      if (s === 0) { clearInterval(id); onExpire(); }
    };
    const id = setInterval(tick, 1000);
    tick();
    return () => clearInterval(id);
  }, [cart, onExpire]);

  return left;
}

export default function App() {
  // screen = { name: "movies" | "showtimes" | "theatres" | "seats" | "checkout" | "done" | "bookings" | "admin", ...data }
  const [screen, setScreen] = useState({ name: "movies" });

  // This browser tab's checkout id, and the checkout itself
  const [sessionId] = useState(getSessionId);
  const [cart, setCart] = useState(EMPTY_CART);
  const [notice, setNotice] = useState(""); // a message shown above the page (for example "hold ended")

  // Reload the cart from the server
  const refreshCart = useCallback(
    () => api.cart(sessionId).then(setCart).catch(() => {}),
    [sessionId]
  );

  // After a page refresh, restore the checkout from the server
  useEffect(() => { refreshCart(); }, [refreshCart]);

  // The hold ran out: the server has already released the seats. Tell the user and reload.
  const handleExpire = useCallback(() => {
    setNotice("Your seat hold ended, so the seats were released. Please choose them again.");
    refreshCart();
  }, [refreshCart]);
  const secondsLeft = useCountdown(cart, handleExpire);

  // Hide the notice after a few seconds
  useEffect(() => {
    if (!notice) return;
    const t = setTimeout(() => setNotice(""), 10000);
    return () => clearTimeout(t);
  }, [notice]);

  // Admin lock. The backend gives us a TOKEN when the password is right.
  // The token lives only in memory: null = locked. A page refresh locks it again.
  const [adminToken, setAdminToken] = useState(null);
  const [showLogin, setShowLogin] = useState(false); // is the password popup open?

  // AUTO-LOCK: whenever the user is NOT on the admin page, forget the token.
  useEffect(() => {
    if (screen.name !== "admin") setAdminToken(null);
  }, [screen.name]);

  // Which top tab is highlighted. The booking flow counts as "Movies", except a seat map opened
  // from the Theatres page ("Theatres") or from the checkout ("Checkout").
  let tab = "movies";
  if (["bookings", "admin", "theatres", "checkout"].includes(screen.name)) tab = screen.name;
  if (screen.name === "seats" && screen.from === "theatres") tab = "theatres";
  if (screen.name === "seats" && screen.from === "checkout") tab = "checkout";

  // Go back to the home page (the movie list) from anywhere
  const goHome = () => setScreen({ name: "movies" });

  // Header Checkout button: always opens the Checkout page (it shows an empty state if nothing is held)
  const openCheckout = () => setScreen({ name: "checkout" });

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
      {/* Header: logo on the left, tabs in the centre, Checkout and Admin on the right */}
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

        <div className="header-right">
          {/* Checkout: a badge with the number of held seats and the time left */}
          <button className={"checkout-btn" + (tab === "checkout" ? " active" : "")} onClick={openCheckout}>
            <span aria-hidden="true">🛒</span> Checkout
            {cart.totalSeats > 0 && <span className="cart-badge">{cart.totalSeats}</span>}
            {cart.totalSeats > 0 && (
              <span className={"cart-timer" + (secondsLeft <= 60 ? " urgent" : "")}>{formatCountdown(secondsLeft)}</span>
            )}
          </button>

          {/* Admin stands alone, with a lock that opens when unlocked */}
          <button className={"admin-btn" + (tab === "admin" ? " active" : "")} onClick={openAdmin}>
            <span aria-hidden="true">{adminToken ? "🔓" : "🔒"}</span> Admin
          </button>
        </div>
      </header>

      <main>
        {notice && (
          <div className="notice warn app-notice" role="status">
            <span>{notice}</span>
            <button className="link" onClick={() => setNotice("")}>Dismiss</button>
          </div>
        )}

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
            sessionId={sessionId}
            cart={cart}
            onCartChange={setCart}
            onRefreshCart={refreshCart}
            onGoCheckout={openCheckout}
            // "Back" returns to wherever the user came from
            backLabel={
              screen.from === "checkout" ? "← Checkout" : screen.from === "theatres" ? "← Theatres" : "← Showtimes"
            }
            onBack={() => {
              if (screen.from === "checkout") return setScreen({ name: "checkout" });
              if (screen.from === "theatres") {
                return setScreen({ name: "theatres", theatreId: screen.theatreId, date: screen.date });
              }
              setScreen({ name: "showtimes", movie: screen.movie, date: screen.date });
            }}
          />
        )}

        {/* The checkout: every show in the cart, the hold timer, name and phone */}
        {screen.name === "checkout" && (
          <Checkout
            sessionId={sessionId}
            cart={cart}
            secondsLeft={secondsLeft}
            onCartChange={setCart}
            onRefreshCart={refreshCart}
            onBooked={(bookings) => {
              setCart(EMPTY_CART); // the server already deleted the holds
              setScreen({ name: "done", bookings });
            }}
            onBrowse={goHome}
            onAddMore={() => setScreen({ name: "theatres", theatreId: cart.theatreId })}
            onChangeSeats={(item) =>
              setScreen({ name: "seats", from: "checkout", showId: item.showId, count: item.seats.length })
            }
          />
        )}

        {screen.name === "done" && (
          <Confirmation
            bookings={screen.bookings}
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