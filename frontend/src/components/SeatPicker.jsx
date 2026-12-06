// SeatPicker.jsx: the seat map.
//   green      = free
//   pastel red = booked
//   amber      = held in ANOTHER customer's checkout (becomes green again if they do not finish in time)
//   light gray = your selection
// Click any free seat and the app selects the nearest N seats together.
// "Add to checkout" HOLDS those seats for a few minutes and puts them in the checkout.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api } from "../api";
import { useConfig } from "../config";
import { findBestSeats, formatDateTime, groupSeats } from "../utils";
import { ErrorBox, Spinner } from "./Common";

// sessionId       : identifies this browser's checkout (see session.js)
// cart            : the checkout as the server knows it (see App.jsx)
// onCartChange(c) : give App a fresh cart from the server
// onRefreshCart() : ask App to reload the cart
// onGoCheckout()  : open the Checkout page
export default function SeatPicker({
  showId, initialCount, sessionId, cart, backLabel,
  onBack, onCartChange, onRefreshCart, onGoCheckout,
}) {
  const { minSeats, maxSeats, pollSeconds, holdMinutes } = useConfig();

  const [data, setData] = useState(null);           // { show, seats } from the API
  const [loadError, setLoadError] = useState("");
  const [count, setCount] = useState(initialCount); // how many seats the user wants
  const [selected, setSelected] = useState([]);     // ids of the selected seats
  const [anchorId, setAnchorId] = useState(null);   // the seat the user last clicked
  const [notice, setNotice] = useState("");         // helpful messages above the map
  const [adding, setAdding] = useState(false);      // true while "Add to checkout" is working
  const [addError, setAddError] = useState("");

  // touched = has the user picked seats on this screen yet?
  // If not, the selection simply shows the seats this checkout already holds for this show.
  const touched = useRef(false);

  // A ref always holds the latest selection, so the background refresh can read it
  // without being re-created on every click.
  const selectedRef = useRef([]);
  useEffect(() => { selectedRef.current = selected; }, [selected]);

  // Load the seat map. "silent" = a background refresh (don't show errors).
  const load = useCallback(async (silent) => {
    try {
      const d = await api.seatMap(showId, sessionId);
      setData(d);
      setLoadError("");

      if (!touched.current) {
        // Nothing picked yet: the selection mirrors the seats already held for this show
        setSelected(d.seats.filter((s) => s.mine).map((s) => s.id));
      } else {
        // If someone else took one of OUR selected seats, drop the selection and say so.
        const taken = new Set(d.seats.filter((s) => s.booked || s.held).map((s) => s.id));
        if (selectedRef.current.some((id) => taken.has(id))) {
          setSelected([]);
          setNotice("Some of your seats were just taken by someone else. Please pick again.");
        }
      }
    } catch (e) {
      if (!silent) setLoadError(e.message);
    }
  }, [showId, sessionId]);

  // Load now, then every few seconds. The cleanup stops the timer when leaving the screen.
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
    touched.current = true;
    setAddError("");
    setAnchorId(seat.id);
    const best = findBestSeats(layout.sections, seat, n);
    if (!best) {
      setSelected([]);
      setNotice(`There aren't ${n} free seats together near ${seat.label}. Try another spot or fewer seats.`);
      return;
    }
    setNotice("");
    setSelected(best.map((s) => s.id));
  }, [layout]);

  // The user changed the seat count: re-pick around the same seat.
  function changeCount(n) {
    setCount(n);
    const anchor = seatById.get(anchorId ?? selected[0]);
    if (anchor && !anchor.booked && !anchor.held) choose(anchor, n);
    else { touched.current = true; setSelected([]); }
  }

  // "Add to checkout": the server HOLDS the selected seats (all or nothing).
  async function addToCheckout() {
    if (adding) return;
    setAdding(true);
    setAddError("");
    try {
      const newCart = await api.setCartShow({ sessionId, showId, seatIds: selected });
      onCartChange(newCart);
      onGoCheckout();
    } catch (e) {
      setAddError(e.message); // e.g. "Seat(s) A3 are being held by another customer..."
      if (e.status === 409) { load(true); onRefreshCart(); }
    } finally {
      setAdding(false);
    }
  }

  // "Clear checkout": release every seat held in the current checkout
  async function clearCheckout() {
    setAddError("");
    try {
      onCartChange(await api.clearCart(sessionId));
      load(true);
    } catch (e) {
      setAddError(e.message);
    }
  }

  if (loadError && !data) return <ErrorBox message={loadError} onRetry={() => load(false)} />;
  if (!data) return <Spinner label="Loading seats…" />;

  const started = data.show.started;
  const labels = selected.map((id) => seatById.get(id)?.label).filter(Boolean);

  // THE SAME-THEATRE RULE (the server enforces it too): a checkout that already holds seats in
  // another theatre blocks this one until it is completed or cleared.
  const blocked = cart.totalSeats > 0 && cart.theatreId !== data.show.theatreId;
  const inCart = cart.items.some((i) => i.showId === showId);

  return (
    <section>
      <button className="back" onClick={onBack}>{backLabel}</button>
      <h1 className="page-title">{data.show.movie}</h1>
      <p className="page-sub">{data.show.theatre} · {formatDateTime(data.show.startsAt)}</p>

      {blocked && (
        <div className="notice warn block-banner" role="alert">
          <p>
            Your checkout has <strong>{cart.totalSeats} ticket{cart.totalSeats > 1 ? "s" : ""}</strong> at{" "}
            <strong>{cart.theatre}</strong>. Tickets from a different theatre can't be added until you
            complete or clear that checkout.
          </p>
          <div className="banner-actions">
            <button className="primary" onClick={onGoCheckout}>View checkout</button>
            <button className="ghost" onClick={clearCheckout}>Clear checkout</button>
          </div>
        </div>
      )}

      {/* Seat count chips (from the minimum to the maximum in the database) */}
      <div className="count-line">
        <span>Seats:</span>
        {Array.from({ length: maxSeats - minSeats + 1 }, (_, i) => minSeats + i).map((n) => (
          <button key={n} className={"mini" + (n === count ? " active" : "")} onClick={() => changeCount(n)}>
            {n}
          </button>
        ))}
      </div>

      {started && <div className="notice warn">This show has started, so booking is closed.</div>}
      {!started && !blocked && !notice && selected.length === 0 && (
        <div className="notice">Tap any green seat. We'll pick {count} seat{count > 1 ? "s" : ""} together for you.</div>
      )}
      {notice && <div className="notice warn">{notice}</div>}

      {/* Legend */}
      <div className="legend">
        <span><i className="dot free" /> Available</span>
        <span><i className="dot booked" /> Booked</span>
        <span><i className="dot held" /> Held by others ({holdMinutes} min)</span>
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
                      const cls = seat.booked ? "booked" : seat.held ? "held" : picked ? "picked" : "free";
                      const state = seat.booked ? "booked" : seat.held ? "held by another customer" : picked ? "selected" : "available";
                      return (
                        <button
                          key={seat.id}
                          className={"seat " + cls}
                          style={{ gridColumn: seat.col }}
                          disabled={seat.booked || seat.held || started || blocked}
                          onClick={() => choose(seat, count)}
                          title={`${seat.label} (${state})`}
                          aria-label={`Seat ${seat.label}, ${state}`}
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

      {/* Bottom bar: appears once seats are selected. No inputs: just the seats and one button. */}
      {selected.length > 0 && !started && !blocked && (
        <div className="bookbar">
          <div className="bookbar-inner simple">
            <div className="bookbar-seats">
              <strong>{labels.join(", ")}</strong>
              <span>{selected.length} seat{selected.length > 1 ? "s" : ""} · held for {holdMinutes} min once added</span>
            </div>
            <button className="primary" onClick={addToCheckout} disabled={adding}>
              {adding ? "Holding seats…" : inCart ? "Update checkout" : "Add to checkout"}
            </button>
          </div>
          {addError && <div className="bar-error" role="alert">{addError}</div>}
        </div>
      )}

      {/* An error when the bar is hidden (for example while blocked) */}
      {addError && (selected.length === 0 || blocked) && <div className="notice warn" role="alert">{addError}</div>}
    </section>
  );
}