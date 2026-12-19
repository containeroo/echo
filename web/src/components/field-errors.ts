// Native controls and server-side validation share the same accessible feedback.
type Field = HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement;

let nextErrorID = 0;

// Narrow delegated events to controls with constraint validation.
function isField(target: EventTarget | null): target is Field {
  return (
    target instanceof HTMLInputElement ||
    target instanceof HTMLSelectElement ||
    target instanceof HTMLTextAreaElement
  );
}

// Keep help text intact and place feedback outside composite controls.
function errorMessage(field: Field): HTMLElement {
  const existing = field.dataset.fieldError;
  const message = existing && document.getElementById(existing);
  if (message) return message;

  const schedule = field.form?.querySelector<HTMLElement>(
    `[data-schedule-error="${CSS.escape(field.name)}"]`,
  );
  if (schedule) {
    field.dataset.fieldError = schedule.id;
    return schedule;
  }

  const error = document.createElement("small");
  error.className = "field-error";
  error.id = `field-error-${++nextErrorID}`;
  const control = field.closest(".password-field, .secret-input") ?? field;
  control.after(error);
  field.dataset.fieldError = error.id;
  const help = field.getAttribute("aria-describedby") ?? "";
  field.setAttribute("aria-describedby", `${help} ${error.id}`.trim());
  return error;
}

// Reveal invalid controls even when the editor has collapsed their section.
function showError(field: Field, text: string): void {
  for (
    let parent = field.parentElement;
    parent;
    parent = parent.parentElement
  ) {
    if (parent instanceof HTMLDetailsElement) parent.open = true;
  }

  field.setAttribute("aria-invalid", "true");
  field.dispatchEvent(new Event("secret-input-refresh"));
  const message = errorMessage(field);
  message.hidden = false;
  message.textContent = text;
}

// Remove only feedback owned by this component.
export function clearFieldError(field: Field): void {
  const id = field.dataset.fieldError;
  if (!id) return;
  const error = document.getElementById(id);
  if (!error || !error.textContent) return;
  error.textContent = "";
  error.hidden = true;
  field.removeAttribute("aria-invalid");
  field.dispatchEvent(new Event("secret-input-refresh"));
}

// Display every returned field problem and focus the first affected control.
export function showFieldProblems(
  form: HTMLFormElement,
  problems: Record<string, unknown>,
): boolean {
  let first: Field | undefined;
  for (const [name, message] of Object.entries(problems)) {
    const field = form.querySelector(`[name="${CSS.escape(name)}"]`);
    if (!isField(field) || typeof message !== "string" || !message) continue;
    showError(field, message);
    first ??= field;
  }
  first?.focus();
  return first !== undefined;
}

// Native validation fires one event per invalid control before a submission.
export function initFieldErrors(): void {
  let first: Field | undefined;
  document.addEventListener(
    "invalid",
    (event) => {
      const field = event.target;
      if (!isField(field) || !field.form) return;
      event.preventDefault();
      const message = field.dataset.requiredMessage ?? field.validationMessage;
      const feedback = field.form.querySelector("[data-environment-error]");
      if (!field.validity.customError || feedback?.textContent !== message) {
        showError(field, message);
      }
      if (first) return;
      first = field;
      requestAnimationFrame(() => {
        first?.focus();
        first = undefined;
      });
    },
    true,
  );

  document.addEventListener(
    "input",
    (event) => {
      if (isField(event.target)) clearFieldError(event.target);
    },
    true,
  );
  document.addEventListener("reset", (event) => {
    if (event.target instanceof HTMLFormElement) clearFormErrors(event.target);
  });
}

// Reset stale messages before the next enhanced submission.
export function clearFormErrors(form: HTMLFormElement): void {
  for (const field of form.querySelectorAll<Field>("[data-field-error]")) {
    clearFieldError(field);
  }
}
