// AdminLogin.jsx: the password popup shown when someone clicks the Admin lock.
// The password is checked by the BACKEND against the hash in admin_master.
// On success the backend returns a token, which App.jsx keeps in memory.
import { useEffect, useRef, useState } from "react";
import { api } from "../api";

export default function AdminLogin({ onSuccess, onClose }) {
  const [value, setValue] = useState("");   // what the user has typed
  const [error, setError] = useState("");   // message under the input
  const [busy, setBusy] = useState(false);  // true while the backend is checking
  const inputRef = useRef(null);            // lets us focus the input automatically

  // Put the cursor in the password box as soon as the popup opens
  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  // Pressing Escape closes the popup
  useEffect(() => {
    const onKey = (e) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey); // cleanup when it closes
  }, [onClose]);

  // Ask the backend to check the password
  async function submit() {
    if (!value || busy) return;
    setBusy(true);
    try {
      const { token } = await api.adminLogin(value);
      onSuccess(token); // App unlocks the admin page
    } catch (e) {
      setError(e.message);          // "Incorrect password..." or a network message
      setValue("");                 // clear the box
      inputRef.current?.focus();    // and let them type again straight away
    } finally {
      setBusy(false);
    }
  }

  return (
    // Clicking the dark background closes the popup
    <div className="overlay" onClick={onClose}>
      {/* stopPropagation: clicks INSIDE the box must not close it */}
      <div className="modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="Admin login">
        <div className="lock-icon" aria-hidden="true">🔒</div>
        <h3>Admin access</h3>
        <p className="muted">Enter the password to continue.</p>

        <input
          ref={inputRef}
          className="input pw-input"
          type="password"
          placeholder="Password"
          value={value}
          onChange={(e) => { setValue(e.target.value); setError(""); }}
          onKeyDown={(e) => e.key === "Enter" && submit()}
          autoComplete="off"
        />

        {error && <p className="modal-error" role="alert">{error}</p>}

        <div className="login-actions">
          <button className="primary" onClick={submit} disabled={busy}>
            {busy ? "Checking…" : "Unlock"}
          </button>
        </div>
      </div>
    </div>
  );
}