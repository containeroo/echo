import { required } from "../lib/dom";

// Limit each operation to the reviewed rows on the current page.
export function initBulk(table: HTMLTableElement) {
  const toggle =
    document.querySelector<HTMLButtonElement>("[data-select-mode]");
  if (!toggle) return () => false;
  const bar = required(document, "[data-bulk]", HTMLElement);
  const all = required(bar, "input", HTMLInputElement);
  const count = required(bar, "[data-selection]", HTMLElement);
  const dialog = required(document, "#bulk-review", HTMLDialogElement);
  const form = required(dialog, "form", HTMLFormElement);
  const cancel = required(form, "button[type=button]", HTMLButtonElement);
  const submit = required(form, "button[type=submit]", HTMLButtonElement);
  const progress = required(form, "[role=status]", HTMLElement);
  const pause = required(form, "[name=pause]", HTMLSelectElement);
  const actions = bar.querySelectorAll<HTMLButtonElement>("[data-action]");
  let selection: HTMLInputElement[] = [];
  let action = "";
  let busy = false;
  let changed = false;
  const visible = () => [
    ...table.querySelectorAll<HTMLInputElement>(
      "tbody tr:not([hidden]) [data-bulk-id]",
    ),
  ];
  function sync() {
    const rows = visible();
    const checked = rows.filter((row) => row.checked);
    count.textContent = checked.length + " selected";
    all.checked = checked.length > 0 && checked.length === rows.length;
    all.indeterminate = checked.length > 0 && !all.checked;
    all.disabled = !rows.length;
    for (const button of actions) {
      button.disabled =
        !checked.length ||
        checked.some((input) => {
          const paused = input.closest("tr")?.dataset.status === "paused";
          return button.dataset.action === "resume" ? !paused : paused;
        });
    }
  }
  function reset() {
    for (const input of table.querySelectorAll<HTMLInputElement>(
      "[data-bulk-id]",
    )) {
      input.hidden = bar.hidden;
      input.checked = false;
    }
    toggle!.hidden = !table.querySelector("[data-bulk-id]") && bar.hidden;
    sync();
  }
  document.addEventListener("echo:page", reset);
  toggle.addEventListener("click", () => {
    bar.hidden = !bar.hidden;
    toggle.setAttribute("aria-pressed", String(!bar.hidden));
    toggle.textContent = bar.hidden ? "Select" : "Cancel selection";
    reset();
  });
  table.addEventListener("change", sync);
  all.addEventListener("change", () => {
    for (const input of visible()) input.checked = all.checked;
    sync();
  });
  for (const button of actions)
    button.addEventListener("click", () => {
      selection = visible().filter((input) => input.checked);
      action = button.dataset.action!;
      form.reset();
      pause.parentElement!.hidden = action !== "pause";
      progress.textContent = "";
      required(dialog, "h2", HTMLElement).textContent =
        button.textContent + " selected signals";
      required(dialog, "ul", HTMLElement).replaceChildren(
        ...selection.map((input) => {
          const item = document.createElement("li");
          item.textContent = signalLink(input).textContent;
          return item;
        }),
      );
      submit.textContent = button.textContent;
      submit.disabled = false;
      dialog.showModal();
    });
  cancel.addEventListener("click", () => dialog.close());
  dialog.addEventListener("cancel", (event) => {
    if (busy) event.preventDefault();
  });
  dialog.addEventListener("close", () => {
    if (changed) location.reload();
  });
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (busy || submit.disabled) return;
    busy = submit.disabled = cancel.disabled = true;
    form.inert = true;
    const failures: string[] = [];
    let done = 0;
    for (const input of selection) {
      const link = signalLink(input);
      const body = new URLSearchParams({ pause: pause.value });
      const url = link.pathname + "/" + action;
      try {
        const result = await fetch(url, {
          method: "POST",
          headers: { Accept: "application/json", "X-Echo-Form": "1" },
          redirect: "error",
          body,
          signal: AbortSignal.timeout(15000),
        });
        if (!result.ok || typeof (await result.json()).redirect !== "string")
          throw new Error();
        changed = true;
      } catch {
        failures.push(link.textContent.trim());
      }
      progress.textContent = ++done + " of " + selection.length;
    }
    busy = cancel.disabled = form.inert = false;
    if (!failures.length) {
      dialog.close();
      return;
    }
    progress.textContent =
      "Could not confirm changes for " +
      failures.join(", ") +
      ". Check their status before retrying.";
    cancel.textContent = "Close";
    cancel.focus();
  });
  return () => !bar.hidden;
}

// Locate the canonical signal URL even when a group has a custom prefix.
function signalLink(input: HTMLInputElement) {
  return required(input.parentElement!, "[data-row-link]", HTMLAnchorElement);
}
