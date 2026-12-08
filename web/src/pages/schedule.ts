import { required, optional, field } from "../lib/dom";
import { object } from "../lib/api";

// Initialize the interval and cron editor.
export function initSchedules(): void {
  const form = optional(document, "[data-signal-schedule]", HTMLFormElement);
  if (form) initSchedule(form);

  // Toggle schedule controls and request cron previews.
  function initSchedule(form: HTMLFormElement) {
    const interval = required(form, "[data-interval]", HTMLFieldSetElement);
    const cron = required(form, "[data-cron]", HTMLFieldSetElement);
    const previewSection = required(form, "[data-cron-preview]", HTMLDivElement);
    const preview = required(previewSection, "output", HTMLOutputElement);
    let request: AbortController | undefined;

    function updateSchedule() {
      const usesCron =
        form.querySelector<HTMLInputElement>('input[name="schedule"]:checked')
          ?.value === "cron";
      interval.hidden = interval.disabled = usesCron;
      cron.hidden = cron.disabled = !usesCron;
      previewSection.hidden = !usesCron;
      request?.abort();
      preview.textContent = "";
    }

    // Editing unrelated signal metadata must not discard an existing cron preview.
    form.addEventListener("input", (event) => {
      if (
        event.target instanceof HTMLInputElement &&
        ["schedule", "cron", "timezone"].includes(event.target.name)
      ) {
        updateSchedule();
      }
    });
    updateSchedule();

    required(form, "[data-preview]", HTMLButtonElement).addEventListener(
      "click",
      async () => {
        request?.abort();
        request = new AbortController();
        const params = new URLSearchParams({
          cron: field(form, "cron").value,
          timezone: field(form, "timezone").value,
        });
        try {
          const response = await fetch(
            form.dataset.signalSchedule + "?" + params,
            {
              signal: request.signal,
            },
          );
          const result: unknown = await response.json();
          if (
            response.ok &&
            Array.isArray(result) &&
            result.every((value) => typeof value === "string")
          ) {
            preview.textContent = result.join("\n");
            return;
          }
          const error = object(result)?.error;
          preview.textContent =
            typeof error === "string" ? error : "Preview unavailable.";
        } catch (error) {
          if (!(error instanceof DOMException && error.name === "AbortError"))
            preview.textContent = "Preview unavailable.";
        }
      },
    );
  }
}
