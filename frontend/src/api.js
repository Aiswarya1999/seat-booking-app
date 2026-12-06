// api.js: every call to the backend goes through this one file.
// Components never use fetch() directly, so error handling lives in one place.

// The browser (on your PC) calls the backend on port 8080.
const API_URL = import.meta.env.VITE_API_URL || "http://localhost:8080";

// A custom error that carries the backend's error code and message.
export class ApiError extends Error {
  constructor(status, code, message) {
    super(message);
    this.status = status; // HTTP status, e.g. 409
    this.code = code;     // stable code, e.g. "seat_taken"
  }
}

// Sends one request and returns the parsed JSON.
// "token" is the admin token: when given, it is sent in the X-Admin-Token header.
// Throws ApiError with a human-readable message on any failure.
async function request(path, { method = "GET", body, token } = {}) {
  const headers = {};
  if (body) headers["Content-Type"] = "application/json";
  if (token) headers["X-Admin-Token"] = token;

  let res;
  try {
    res = await fetch(`${API_URL}/api${path}`, {
      method,
      headers: Object.keys(headers).length ? headers : undefined, // no headers = no extra CORS preflight
      body: body ? JSON.stringify(body) : undefined,
    });
  } catch {
    // fetch itself failed: server down or no network
    throw new ApiError(0, "network", "Cannot reach the server. Check your connection and try again.");
  }

  let data = null;
  try {
    data = await res.json();
  } catch {
    /* the response had no JSON body */
  }

  if (!res.ok) {
    // The backend always sends { error: { code, message } }
    const e = data && data.error;
    throw new ApiError(res.status, e?.code || "error", e?.message || "Something went wrong. Please try again.");
  }
  return data;
}

// One small function per backend endpoint.
export const api = {
  // public
  config: () => request("/config"),
  movies: () => request("/movies"),
  theatres: () => request("/theatres"),
  shows: (theatreId, date) => request(`/theatres/${theatreId}/shows?date=${date}`),
  seatMap: (showId, sessionId) => request(`/shows/${showId}/seats?session=${encodeURIComponent(sessionId || "")}`),
  book: (body) => request("/bookings", { method: "POST", body }),
  bookingsByPhone: (phone) => request(`/bookings?phone=${phone}`),
  cancel: (id, phone) => request(`/bookings/${id}/cancel`, { method: "POST", body: { phone } }),
  
  // checkout cart with seat holds
  cart: (sessionId) => request(`/cart?session=${encodeURIComponent(sessionId)}`),
  setCartShow: (body) => request("/cart/show", { method: "PUT", body }),   // body: { sessionId, showId, seatIds }
  clearCart: (sessionId) => request(`/cart?session=${encodeURIComponent(sessionId)}`, { method: "DELETE" }),
  checkoutCart: (body) => request("/cart/checkout", { method: "POST", body }), // body: { sessionId, name, phone }

  // admin (all but login need the token)
  adminLogin: (password) => request("/admin/login", { method: "POST", body: { password } }),
  createShow: (body, token) => request("/admin/shows", { method: "POST", body, token }),
  deleteShow: (id, token) => request(`/admin/shows/${id}`, { method: "DELETE", token }),
  createMovie: (body, token) => request("/admin/movies", { method: "POST", body, token }),
  createTheatre: (body, token) => request("/admin/theatres", { method: "POST", body, token }),
};