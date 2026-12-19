import { savedDestination, cancelPendingNavigation } from "./unsaved";
import { copySecret } from "./clipboard";
import { object } from "../lib/api";
import {
  clearFormErrors,
  initFieldErrors,
  showFieldProblems,
} from "./field-errors";

// Enable enhanced submission on the existing configuration pages.
export function initForms(): void {
  initFieldErrors();

  // Keep entered settings in place when the server rejects a configuration form.
  for (const form of document.querySelectorAll<HTMLFormElement>(
    "main:is(.page-groups, .page-group-settings, .page-users, .page-receivers, .page-secrets) form[method=post]:not([data-inline-secret]), main.page-password form[data-enhanced-preference], #signal-editor form[method=post]:not(:has(.inspection-fields)), #delete-signal form[method=post], #move-signal form[method=post], form[data-enhanced-form]",
  )) {
    form.setAttribute("data-enhanced-save", "");
    form.addEventListener("submit", async (event) => {
      event.preventDefault();
      if (form.getAttribute("aria-busy") === "true") return;
      const button =
        event.submitter instanceof HTMLButtonElement ||
        event.submitter instanceof HTMLInputElement
          ? event.submitter
          : null;
      const fields = new FormData(form, button);
      form.setAttribute("aria-busy", "true");
      if (button) button.disabled = true;
      form.inert = true;
      let alert = form.querySelector("[role=alert]");
      if (!alert) {
        alert = document.createElement("p");
        alert.setAttribute("role", "alert");
        form.prepend(alert);
      }
      alert.textContent = "";
      clearFormErrors(form);
      try {
        // Submit buttons named "action" shadow the form.action property.
        const url = form.getAttribute("action") || window.location.href;
        const result = await fetch(url, {
          method: "POST",
          headers: { Accept: "application/json", "X-Echo-Form": "1" },
          redirect: "error",
          body: new URLSearchParams(
            Array.from(fields, ([key, value]) => [key, String(value)]),
          ),
        });
        form.inert = false;
        if (!result.headers.get("content-type")?.includes("application/json")) {
          alert.textContent = result.statusText || "Unable to save changes.";
          return;
        }
        const problem = object(await result.json());
        if (result.ok && typeof problem?.redirect === "string") {
          const redirect = savedDestination(form, problem.redirect);
          form.removeAttribute("aria-busy");
          if (typeof problem.ping_token === "string") {
            showPingToken(problem.ping_token, redirect);
            return;
          }
          location.assign(redirect);
          return;
        }
        const problems = object(problem?.problems) ?? {};
        const shown = showFieldProblems(form, problems);
        const summary = typeof problem?.error === "string" ? problem.error : "";
        if (!shown || (summary && !Object.values(problems).includes(summary))) {
          alert.textContent = summary || "Unable to save changes.";
        }
      } catch {
        alert.textContent =
          "Could not reach Echo. Your entries are still here.";
      } finally {
        form.inert = false;
        cancelPendingNavigation(form);
        form.removeAttribute("aria-busy");
        if (button) button.disabled = false;
      }
    });
  }

  // Present newly issued tokens without putting them in the URL or persistent browser storage.
  function showPingToken(token: string, redirect: string) {
    const dialog = document.createElement("dialog");
    dialog.className = "ping-token-dialog";
    dialog.setAttribute("aria-label", "New ping token");
    const heading = document.createElement("h2");
    heading.textContent = "Copy your new ping token";
    const instructions = document.createElement("p");
    instructions.textContent =
      "This token is only shown once. Store it securely and send it in the Authorization: Bearer header.";
    const label = document.createElement("label");
    label.textContent = "Ping token";
    const input = document.createElement("input");
    input.readOnly = true;
    input.autocomplete = "off";
    input.value = token;
    label.append(input);
    const copy = document.createElement("button");
    copy.type = "button";
    copy.textContent = "Copy token";
    copy.addEventListener("click", () => copySecret(input, copy));
    const done = document.createElement("button");
    done.type = "button";
    done.textContent = "Continue";
    done.addEventListener("click", () => {
      input.value = "";
      location.assign(redirect);
    });
    dialog.addEventListener("cancel", (event) => event.preventDefault());
    dialog.append(heading, instructions, label, copy, done);
    document.body.append(dialog);
    dialog.showModal();
    input.select();
  }
}
