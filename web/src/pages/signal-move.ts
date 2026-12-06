import { optional, required } from "../lib/dom";

// Initialize the signal transfer dialog without submitting the signal editor.
export function initSignalMove(): void {
  const dialog = optional(document, "#move-signal", HTMLDialogElement);
  const editor = optional(document, ".signal-editor-form", HTMLFormElement);
  if (!dialog || !editor) return;

  const opener = required(
    editor,
    '[data-open-dialog="move-signal"]',
    HTMLButtonElement,
  );
  const form = required(dialog, "[data-move-signal-form]", HTMLFormElement);
  const destination = required(form, '[name="destination"]', HTMLSelectElement);
  const choices = required(form, "[data-move-receiver-choices]", HTMLElement);
  const status = required(form, "[data-move-receiver-status]", HTMLElement);
  const submit = required(form, "[data-move-submit]", HTMLButtonElement);
  const warning = required(form, "[data-move-unsaved]", HTMLElement);
  const discard = required(form, "[data-move-discard]", HTMLInputElement);
  let baseline = "";
  let pending: AbortController | undefined;
  let loadedDestination = "";

  // Wait for other editor initializers to finish setting enabled form fields.
  queueMicrotask(() => {
    baseline = editorState(editor);
  });

  // Keep submission disabled until the current destination has loaded and edits are acknowledged.
  function updateSubmit(): void {
    submit.disabled =
      form.getAttribute("aria-busy") === "true" ||
      !loadedDestination ||
      loadedDestination !== destination.value ||
      (!discard.disabled && !discard.checked);
  }

  // Cancel stale requests and clear assignments before switching destinations.
  function resetChoices(): void {
    pending?.abort();
    pending = undefined;
    loadedDestination = "";
    choices.replaceChildren();
    status.textContent = "Choose a destination group to see its receivers.";
    updateSubmit();
  }

  opener.addEventListener("click", () => {
    const dirty = editorState(editor) !== baseline;
    warning.hidden = !dirty;
    discard.disabled = !dirty;
    discard.required = dirty;
    discard.checked = false;
    updateSubmit();
  });
  discard.addEventListener("change", updateSubmit);
  // Once submitted, do not imply that closing the dialog can cancel a committed transfer.
  dialog.addEventListener("cancel", (event) => {
    if (form.getAttribute("aria-busy") === "true") event.preventDefault();
  });
  dialog.addEventListener("click", (event) => {
    if (form.getAttribute("aria-busy") !== "true") return;
    if (
      event.target instanceof Element &&
      event.target.closest("[data-close-dialog]")
    ) {
      event.stopPropagation();
    }
  });
  dialog.addEventListener("close", () => {
    form.reset();
    resetChoices();
  });

  destination.addEventListener("change", async () => {
    resetChoices();
    const selected = destination.value;
    if (!selected) return;

    const request = new AbortController();
    pending = request;
    status.textContent = "Loading destination receivers…";
    const url = new URL(form.action + "/receivers");
    url.searchParams.set("destination", selected);
    try {
      const response = await fetch(url, { signal: request.signal });
      if (
        !response.ok ||
        response.headers.get("X-Echo-Fragment") !== "move-receiver-choices"
      ) {
        throw new Error("Receiver choices unavailable");
      }
      const fragment = await response.text();
      if (request.signal.aborted || destination.value !== selected) return;

      // Only insert the escaped, explicitly identified same-origin server fragment.
      choices.innerHTML = fragment;
      loadedDestination = selected;
      status.textContent = "";
      updateSubmit();
    } catch {
      if (!request.signal.aborted) {
        status.textContent =
          "Unable to load receivers. Choose the destination again or reopen the dialog.";
      }
    } finally {
      if (pending === request) pending = undefined;
    }
  });

  // Block implicit form submission while loading or before unsaved edits are acknowledged.
  form.addEventListener(
    "submit",
    (event) => {
      updateSubmit();
      if (!submit.disabled) return;
      event.preventDefault();
      event.stopImmediatePropagation();
    },
    true,
  );
}

// Capture the effective submitted fields, excluding action buttons and disabled inputs.
function editorState(form: HTMLFormElement): string {
  return JSON.stringify(Array.from(new FormData(form).entries()));
}
