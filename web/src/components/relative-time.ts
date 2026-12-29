const MILLISECONDS_PER_SECOND = 1000;
const SECONDS_PER_MINUTE = 60;
const SECONDS_PER_HOUR = 60 * SECONDS_PER_MINUTE;
const SECONDS_PER_DAY = 24 * SECONDS_PER_HOUR;
// Show elapsed time while preserving the exact UTC timestamp in the title.
export function updateRelativeTimes(): void {
  for (const time of document.querySelectorAll<HTMLTimeElement>(
    "time[data-relative]",
  )) {
    const seconds = Math.floor(
      (Date.now() - Date.parse(time.dateTime)) / MILLISECONDS_PER_SECOND,
    );
    if (!Number.isFinite(seconds)) continue;
    const value = relativeTime(Math.max(0, seconds));
    if (time.textContent !== value) time.textContent = value;
  }
}

// Display at most two units so recent pings remain precise without widening the table.
function relativeTime(seconds: number): string {
  const units: [number, string, number, string][] = [
    [SECONDS_PER_DAY, "d", SECONDS_PER_HOUR, "h"],
    [SECONDS_PER_HOUR, "h", SECONDS_PER_MINUTE, "m"],
    [SECONDS_PER_MINUTE, "m", 1, "s"],
  ];
  for (const [size, label, nextSize, nextLabel] of units) {
    if (seconds < size) continue;
    const primary = `${Math.floor(seconds / size)}${label}`;
    const remainder = Math.floor((seconds % size) / nextSize);
    return `${primary}${remainder ? ` ${remainder}${nextLabel}` : ""} ago`;
  }
  return `${seconds}s ago`;
}

export function initRelativeTimes() {
  if (document.querySelector("time[data-relative],#signal-status")) {
    updateRelativeTimes();
    setInterval(updateRelativeTimes, MILLISECONDS_PER_SECOND);
  }
}
