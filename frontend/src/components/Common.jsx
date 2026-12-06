// Common.jsx: two tiny pieces used by several screens.

// A spinning loader with an optional label.
export function Spinner({ label = "Loading…" }) {
  return (
    <div className="center-note">
      <div className="spinner" />
      <p>{label}</p>
    </div>
  );
}

// An error message with an optional "Try again" button.
export function ErrorBox({ message, onRetry }) {
  return (
    <div className="error-box" role="alert">
      <p>{message}</p>
      {onRetry && (
        <button className="ghost" onClick={onRetry}>
          Try again
        </button>
      )}
    </div>
  );
}