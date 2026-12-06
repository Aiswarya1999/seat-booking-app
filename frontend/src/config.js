// config.js: the app settings that live in the database (admin_master).
// useConfig() gives a component { minSeats, maxSeats, pollSeconds }.
// It starts with sensible defaults, then updates as soon as the backend answers.
import { useEffect, useState } from "react";
import { api } from "./api";

const DEFAULTS = { minSeats: 1, maxSeats: 4, pollSeconds: 5 };
let lastKnown = DEFAULTS; // remembered between screens so there is no flicker

export function useConfig() {
  const [config, setConfig] = useState(lastKnown);

  useEffect(() => {
    let cancelled = false;
    api
      .config()
      .then((c) => {
        lastKnown = c;
        if (!cancelled) setConfig(c);
      })
      .catch(() => {
        /* keep the defaults if the backend cannot be reached */
      });
    return () => { cancelled = true; };
  }, []);

  return config;
}