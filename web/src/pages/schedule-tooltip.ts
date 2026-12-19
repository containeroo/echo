import { describeCron } from "./schedule";

// Build the description on demand so relative dates stay current across midnight.
export function scheduleTooltip(cell: HTMLElement, now = new Date()): string {
  const { schedule, timezone, expected, deadline, paused } = cell.dataset;
  const lines = schedule ? [describeCron(schedule)] : [describeInterval(cell)];
  if (timezone) lines.push(`Timezone: ${timezone}`);
  if (paused !== undefined) lines.push("Monitoring paused");

  if (expected && deadline) {
    const format = scheduleClock(timezone, now);
    lines.push(`Next expected: ${format(expected)}`);
    lines.push(`Missing after: ${format(deadline)}`);
  }

  return lines.join("\n");
}

// Expand compact Go durations such as 1h30m without changing the table text.
function describeInterval(cell: HTMLElement): string {
  const duration =
    cell.querySelector("[data-compact-duration]")?.textContent ?? "";
  const units: Record<string, string> = { h: "hour", m: "minute", s: "second" };
  const parts = duration.matchAll(/([\d.]+)(ms|µs|ns|h|m|s)/g);
  const words = [];
  for (const [, value, unit] of parts) {
    if (!unit || !units[unit]) return `Every ${duration}`;
    if (Number(value))
      words.push(`${value} ${units[unit]}${value === "1" ? "" : "s"}`);
  }
  return `Every ${words.join(" ") || duration}`;
}

// Compare calendar dates in the schedule zone, including on daylight saving days.
function scheduleClock(timeZone: string | undefined, now: Date) {
  let clock: Intl.DateTimeFormat;
  try {
    clock = new Intl.DateTimeFormat("en-GB", {
      timeZone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
      hourCycle: "h23",
    });
  } catch {
    // The browser may have older timezone data than the server.
    return (iso: string) => iso;
  }

  function local(date: Date) {
    const parts = Object.fromEntries(
      clock.formatToParts(date).map(({ type, value }) => [type, value]),
    );
    const { year, month, day, hour, minute, second } = parts;
    return {
      dayNumber:
        Date.UTC(Number(year), Number(month) - 1, Number(day)) / 86_400_000,
      date: `${year}-${month}-${day}`,
      time: `${hour}:${minute}${second === "00" ? "" : ":" + second}`,
    };
  }

  const today = local(now).dayNumber;
  const labels: Record<number, string> = {
    [-1]: "Yesterday",
    0: "Today",
    1: "Tomorrow",
  };
  return (iso: string) => {
    const { dayNumber, date, time } = local(new Date(iso));
    return `${labels[dayNumber - today] ?? date} at ${time}`;
  };
}
