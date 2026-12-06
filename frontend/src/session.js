// session.js: a random id that identifies THIS browser tab's checkout to the backend.
// There is no login, so this id is how the backend knows which seat holds are yours.
// It is kept in sessionStorage: a page refresh keeps your checkout, but a NEW TAB counts as
// a new customer (handy for testing two customers at once).
const KEY = "showbiz-session";
const VALID = /^[A-Za-z0-9-]{16,64}$/; // the same rule the backend uses
let memoryId = null;                   // used when storage is blocked

function makeId() {
  if (window.crypto && window.crypto.randomUUID) return window.crypto.randomUUID();
  // fallback: 16 random bytes written as hex
  const bytes = new Uint8Array(16);
  window.crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

export function getSessionId() {
  if (memoryId) return memoryId;
  try {
    const saved = sessionStorage.getItem(KEY);
    if (saved && VALID.test(saved)) {
      memoryId = saved;
      return saved;
    }
  } catch {
    /* storage can be blocked; fall through */
  }
  memoryId = makeId();
  try {
    sessionStorage.setItem(KEY, memoryId);
  } catch {
    /* not important */
  }
  return memoryId;
}