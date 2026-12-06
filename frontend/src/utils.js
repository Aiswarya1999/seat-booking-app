// utils.js: helpers for dates, times and the seat-selection logic.
// All show times are shown in the theatres' timezone, whatever the browser's timezone is.
export const TZ = "Asia/Kolkata";

// Today's date as "YYYY-MM-DD" in the theatres' timezone.
export function todayStr() {
  return new Date().toLocaleDateString("en-CA", { timeZone: TZ });
}

// Adds n days to a "YYYY-MM-DD" string. Done in UTC so daylight saving can't interfere.
export function addDays(dateStr, n) {
  const ms = Date.parse(dateStr + "T00:00:00Z") + n * 86400000;
  return new Date(ms).toISOString().slice(0, 10);
}

// Label for a date chip, e.g. { weekday: "Sat", day: "5 Dec" }.
export function dayLabel(dateStr) {
  const d = new Date(dateStr + "T00:00:00Z");
  return {
    weekday: d.toLocaleDateString("en-IN", { weekday: "short", timeZone: "UTC" }),
    day: d.toLocaleDateString("en-IN", { day: "numeric", month: "short", timeZone: "UTC" }),
  };
}

// "7:35 AM"
export const formatTime = (iso) =>
  new Date(iso)
    .toLocaleTimeString("en-IN", { hour: "numeric", minute: "2-digit", hour12: true, timeZone: TZ })
    .toUpperCase();

// "Sat, 5 Dec, 7:35 AM"
export const formatDateTime = (iso) =>
  new Date(iso)
    .toLocaleString("en-IN", {
      weekday: "short", day: "numeric", month: "short",
      hour: "numeric", minute: "2-digit", hour12: true, timeZone: TZ,
    })
    .toUpperCase();

// 158 -> "2h 38m"
export const formatDuration = (min) => `${Math.floor(min / 60)}h ${String(min % 60).padStart(2, "0")}m`;

// Remember the customer's name and phone in the browser so they don't retype them.
export function loadContact() {
  try {
    return JSON.parse(localStorage.getItem("contact")) || { name: "", phone: "" };
  } catch {
    return { name: "", phone: "" };
  }
}
export function saveContact(name, phone) {
  try {
    localStorage.setItem("contact", JSON.stringify({ name, phone }));
  } catch {
    /* storage can be blocked; not important */
  }
}

// Turns the flat seat list from the API into sections > rows > seats,
// plus the list of grid columns that really contain seats.
export function groupSeats(seats) {
  const sections = [];
  const sectionByName = new Map();
  const rowByLabel = new Map();
  const cols = new Set();

  for (const seat of seats) {
    cols.add(seat.col);

    let section = sectionByName.get(seat.section);
    if (!section) {
      section = { name: seat.section, rows: [] };
      sectionByName.set(seat.section, section);
      sections.push(section);
    }

    let row = rowByLabel.get(seat.row);
    if (!row) {
      row = { label: seat.row, seats: [] };
      rowByLabel.set(seat.row, row);
      section.rows.push(row);
    }
    row.seats.push(seat);
  }

  // Left-to-right order inside every row
  for (const row of rowByLabel.values()) row.seats.sort((a, b) => a.col - b.col);

  return { sections, usedCols: [...cols].sort((a, b) => a - b) };
}

// THE SEAT-PICKING BRAIN.
// The user clicked "anchor". Find the best group of `count` seats:
//   - all free (not booked)
//   - side by side in ONE row (column numbers differ by exactly 1, so a seat
//     across an aisle never counts as "next to" another)
//   - as close to the clicked seat as possible
// Returns an array of seats, or null if no such group exists anywhere.
export function findBestSeats(sections, anchor, count) {
  const rows = sections.flatMap((s) => s.rows); // all rows, A to J
  const anchorRowIndex = rows.findIndex((r) => r.label === anchor.row);

  let best = null;
  let bestScore = Infinity;

  rows.forEach((row, rowIndex) => {
    const seats = row.seats;

    // Slide a window of `count` seats along the row
    for (let i = 0; i + count <= seats.length; i++) {
      const windowSeats = seats.slice(i, i + count);

      // The window is valid only if every seat is free and each is next to the previous one
      let valid = true;
      for (let k = 0; k < count; k++) {
        if (windowSeats[k].booked) { valid = false; break; }
        if (k > 0 && windowSeats[k].col - windowSeats[k - 1].col !== 1) { valid = false; break; }
      }
      if (!valid) continue;

      // Score = how far this window is from the clicked seat (lower is better).
      const first = windowSeats[0].col;
      const last = windowSeats[count - 1].col;
      const colDistance = anchor.col < first ? first - anchor.col : anchor.col > last ? anchor.col - last : 0;
      const centre = (first + last) / 2;
      const score =
        Math.abs(rowIndex - anchorRowIndex) * 10 + // changing row is a big penalty
        colDistance * 2 +                          // seats away from the click
        Math.abs(centre - anchor.col) * 0.1;       // tie-break: centre the group on the click

      if (score < bestScore) {
        bestScore = score;
        best = windowSeats;
      }
    }
  });

  return best;
}