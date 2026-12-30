import { required, optional, field } from "../lib/dom";
import { object } from "../lib/api";

// Debounce preview requests while editing schedule fields.
const previewDelay = 300;
// Fields whose edits invalidate the current cron preview.
const scheduleFields = ["cron", "timezone", "grace-period"];

// PreviewRun contains a server-calculated occurrence and its display labels.
type PreviewRun = {
  expected: string;
  deadline: string;
  month: string;
  day: string;
  year: string;
  weekday: string;
  time_label: string;
  deadline_label: string;
};

// Initialize the interval and cron editor.
export function initSchedules(): void {
  const form = optional(document, "[data-signal-schedule]", HTMLFormElement);
  if (form) initSchedule(form);
}

// Toggle schedule controls and refresh the server-calculated preview after edits.
function initSchedule(form: HTMLFormElement): void {
  const interval = required(form, "[data-interval]", HTMLFieldSetElement);
  const cron = required(form, "[data-cron]", HTMLFieldSetElement);
  const section = required(form, "[data-cron-preview]", HTMLDivElement);
  const summary = required(
    section,
    "[data-preview-summary]",
    HTMLParagraphElement,
  );
  const status = required(
    section,
    "[data-preview-status]",
    HTMLParagraphElement,
  );
  const runs = required(section, "[data-preview-runs]", HTMLOListElement);
  const template = required(
    section,
    "[data-preview-run-template]",
    HTMLTemplateElement,
  );
  const refresh = required(section, "[data-preview]", HTMLButtonElement);
  const estimate = optional(form, "[data-history-estimate]", HTMLElement);

  function showEstimate(seconds: number): void {
    if (!estimate) return;
    const limit = Number(estimate.dataset.historyEstimate);
    const span = seconds * limit;
    estimate.hidden = !Number.isFinite(span) || span <= 0;
    if (estimate.hidden) return;
    const days = span / 86400;
    const duration =
      days >= 365
        ? (days / 365).toFixed(1) + " years"
        : days >= 2
          ? days.toFixed(1) + " days"
          : span >= 3600
            ? (span / 3600).toFixed(1) + " hours"
            : Math.ceil(span / 60) + " min";
    estimate.textContent =
      "Estimated ping history at this schedule: " +
      duration +
      " (" +
      limit.toLocaleString() +
      " pings).";
  }

  let timer: number | undefined;
  let request: AbortController | undefined;

  // Clear obsolete results and field errors before starting another request.
  function clearPreview(): void {
    window.clearTimeout(timer);
    request?.abort();
    request = undefined;
    runs.replaceChildren();
    runs.hidden = summary.hidden = true;
    status.textContent = "";
    status.classList.remove("sr-only");
    section.removeAttribute("aria-busy");
    for (const name of scheduleFields) {
      field(form, name).removeAttribute("aria-invalid");
      const error = required(
        form,
        `[data-schedule-error="${name}"]`,
        HTMLElement,
      );
      error.textContent = "";
      error.hidden = true;
    }
  }

  // Keep local validation messages attached to their respective form fields.
  function showError(result: unknown): void {
    const problem = object(result);
    const fields = object(problem?.problems);
    let fieldError = false;
    for (const name of scheduleFields) {
      const message = fields?.[name];
      if (typeof message !== "string") continue;
      const error = required(
        form,
        `[data-schedule-error="${name}"]`,
        HTMLElement,
      );
      error.textContent = message;
      error.hidden = false;
      field(form, name).setAttribute("aria-invalid", "true");
      fieldError = true;
    }
    status.textContent = fieldError
      ? "Check the schedule settings above."
      : typeof problem?.error === "string"
        ? problem.error
        : "Preview unavailable. Try refreshing.";
  }

  // Render one coherent result and ignore requests superseded by newer edits.
  async function loadPreview(): Promise<void> {
    const controller = new AbortController();
    request = controller;
    section.setAttribute("aria-busy", "true");
    status.textContent = "Calculating upcoming runs…";
    const expression = field(form, "cron").value.trim();
    const timezone = field(form, "timezone").value.trim();
    const params = new URLSearchParams({
      cron: expression,
      timezone,
      "grace-period": field(form, "grace-period").value,
    });
    try {
      const response = await fetch(form.dataset.signalSchedule + "?" + params, {
        signal: controller.signal,
        cache: "no-store",
        headers: { Accept: "application/json" },
      });
      const result: unknown = await response.json();
      if (request !== controller) return;
      if (!response.ok) {
        showError(result);
        return;
      }
      if (
        !Array.isArray(result) ||
        result.length === 0 ||
        !result.every(isPreviewRun)
      ) {
        showError(undefined);
        return;
      }
      const first = result.at(0);
      const last = result.at(-1);
      if (first && last && result.length > 1) {
        showEstimate(
          (Date.parse(last.expected) - Date.parse(first.expected)) /
            (1000 * (result.length - 1)),
        );
      }
      runs.replaceChildren(
        ...result.map((run, index) => renderRun(template, run, index)),
      );
      summary.textContent = `${describeCron(expression)} · ${timezone}`;
      summary.hidden = runs.hidden = false;
      status.textContent = "Three upcoming runs calculated.";
      status.classList.add("sr-only");
    } catch {
      if (request === controller) showError(undefined);
    } finally {
      if (request === controller) section.removeAttribute("aria-busy");
    }
  }

  // Schedule an automatic refresh without requesting previews for interval mode.
  function updateSchedule(immediate = false): void {
    const usesCron =
      form.querySelector<HTMLInputElement>('input[name="schedule"]:checked')
        ?.value === "cron";
    interval.hidden = interval.disabled = usesCron;
    cron.hidden = cron.disabled = !usesCron;
    section.hidden = !usesCron;
    clearPreview();
    showEstimate(usesCron ? 0 : intervalSeconds(field(form, "every").value));
    if (!usesCron) return;
    if (!field(form, "cron").value.trim()) {
      status.textContent = "Enter a cron expression to preview upcoming runs.";
      return;
    }
    if (immediate) {
      void loadPreview();
      return;
    }
    status.textContent = "Updating preview…";
    timer = window.setTimeout(() => void loadPreview(), previewDelay);
  }

  form.addEventListener("input", (event) => {
    if (
      event.target instanceof HTMLInputElement &&
      (event.target.name === "schedule" ||
        event.target.name === "every" ||
        scheduleFields.includes(event.target.name))
    ) {
      updateSchedule();
    }
  });
  refresh.addEventListener("click", () => updateSchedule(true));
  updateSchedule(true);
}

// Verify the preview response before using any values to populate the DOM.
function isPreviewRun(value: unknown): value is PreviewRun {
  const run = object(value);
  return (
    !!run &&
    [
      "expected",
      "deadline",
      "month",
      "day",
      "year",
      "weekday",
      "time_label",
      "deadline_label",
    ].every((key) => typeof run[key] === "string")
  );
}

// Populate a server-rendered timeline row using text nodes, not HTML strings.
function renderRun(
  template: HTMLTemplateElement,
  run: PreviewRun,
  index: number,
): DocumentFragment {
  const row = template.content.cloneNode(true) as DocumentFragment;
  for (const key of ["month", "day", "year", "weekday"] as const) {
    required(row, `[data-run-${key}]`, HTMLElement).textContent = run[key];
  }
  required(row, "[data-run-label]", HTMLElement).textContent =
    index === 0 ? "Next expected ping" : "Expected ping";
  const expected = required(row, "[data-run-expected]", HTMLTimeElement);
  expected.dateTime = run.expected;
  expected.textContent = run.time_label;
  expected.title = `${run.day} ${run.month} ${run.year} ${run.time_label}`;
  const deadline = required(row, "[data-run-deadline]", HTMLTimeElement);
  deadline.dateTime = run.deadline;
  deadline.textContent = run.deadline_label;
  return row;
}

// Describe common validated cron patterns without guessing about complex expressions.
export function describeCron(expression: string): string {
  const parts = expression.trim().split(/\s+/);
  if (parts.length !== 5) return `Cron: ${expression}`;
  const [minute, hour, day, month, weekday] = parts;
  if (
    day !== "*" ||
    month !== "*" ||
    minute === undefined ||
    hour === undefined ||
    weekday === undefined
  )
    return `Cron: ${expression}`;
  if (hour === "*" && weekday === "*") {
    if (minute === "*") return "Every minute";
    if (minute === "0") return "Every hour";
    if (minute.startsWith("*/")) {
      const step = Number(minute.slice(2));
      if ([2, 3, 4, 5, 6, 10, 12, 15, 20, 30].includes(step))
        return `Every ${step} minutes`;
    }
  }
  if (minute === "0" && hour.startsWith("*/") && weekday === "*") {
    const step = Number(hour.slice(2));
    if ([2, 3, 4, 6, 8, 12].includes(step)) return `Every ${step} hours`;
  }
  if (!isNumericField(minute, 59) || !isNumericField(hour, 23))
    return `Cron: ${expression}`;
  const time = `${String(Number(hour)).padStart(2, "0")}:${String(Number(minute)).padStart(2, "0")}`;
  if (weekday === "*") return `Every day at ${time}`;
  if (weekday === "1-5" || weekday.toUpperCase() === "MON-FRI")
    return `Weekdays at ${time}`;
  const days = [
    "Sunday",
    "Monday",
    "Tuesday",
    "Wednesday",
    "Thursday",
    "Friday",
    "Saturday",
  ];
  const name = days.find(
    (day, index) =>
      String(index) === weekday ||
      day.slice(0, 3).toUpperCase() === weekday.toUpperCase(),
  );
  return name ? `Every ${name} at ${time}` : `Cron: ${expression}`;
}

// Accept only a single numeric cron field when describing fixed wall-clock times.
function isNumericField(value: string, maximum: number): boolean {
  return (
    value.length > 0 &&
    [...value].every((char) => char >= "0" && char <= "9") &&
    Number(value) <= maximum
  );
}

// Parse common Go duration units for the estimate. Echo validates the submitted interval.
function intervalSeconds(value: string): number {
  const units: Record<string, number> = { h: 3600, m: 60, s: 1, ms: 0.001 };
  let rest = value.trim();
  let seconds = 0;
  while (rest) {
    const match = /^(\d+(?:\.\d+)?)(ms|h|m|s)/.exec(rest);
    if (!match) return 0;
    seconds += Number(match[1]) * Number(units[match[2] ?? ""]);
    rest = rest.slice(match[0].length);
  }
  return seconds;
}
