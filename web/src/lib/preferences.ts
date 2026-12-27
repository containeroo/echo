// Read an optional browser preference without requiring storage availability.
export function readPreference(
  storage: "localStorage" | "sessionStorage",
  key: string,
): string | null {
  try {
    return window[storage].getItem(key);
  } catch {
    return null;
  }
}

// Persist a browser preference when storage is available.
export function writePreference(
  storage: "localStorage" | "sessionStorage",
  key: string,
  value: string,
): void {
  try {
    window[storage].setItem(key, value);
  } catch {
    // The interface remains usable when browser storage is disabled.
  }
}
