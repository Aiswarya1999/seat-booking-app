// App.jsx: temporary test page.
// It calls the backend's /health endpoint and shows the result, so we can confirm frontend, backend and database are connected.
import { useEffect, useState } from "react";

// Backend address. The browser (on your PC) calls port 8080.
const API_URL = import.meta.env.VITE_API_URL || "http://localhost:8080";

export default function App() {
  const [status, setStatus] = useState("checking...");

  // useEffect runs once when the page loads
  useEffect(() => {
    fetch(`${API_URL}/health`)
      .then((res) => res.json())
      .then((data) => setStatus(data.status)) // "ok" means all connected
      .catch(() => setStatus("backend unreachable"));
  }, []);

  return (
    <div style={{ padding: 40, fontFamily: "sans-serif" }}>
      <h1>Seat Booking App</h1>
      <p>Backend status: <strong>{status}</strong></p>
    </div>
  );
}