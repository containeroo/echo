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
  const receiver = required(form, "[name=receiver]", HTMLSelectElement);
  let request: AbortController | undefined;
  async function loadReceivers() {
    receiver.replaceChildren();
    progress.textContent = "Loading receivers…";
    request = new AbortController();
    const signal = request.signal;
    try {
      const response = await fetch(dialog.dataset.receivers!, {
        redirect: "error",
        signal: AbortSignal.any([signal, AbortSignal.timeout(15000)]),
      });
      if (!response.ok) throw new Error();
      const rows: { id: string; name: string; global: boolean }[] =
        await response.json();
      if (signal.aborted) return;
      receiver.add(new Option("Choose receiver", ""));
      for (const row of rows)
        receiver.add(
          new Option(row.name + (row.global ? " · Global" : ""), row.id),
        );
      progress.textContent = rows.length ? "" : "No receivers available.";
      submit.disabled = !rows.length;
    } catch {
      if (!signal.aborted)
        progress.textContent = "Unable to load receivers. Close and try again.";
    }
  }
  const destination = required(form, "[name=destination]", HTMLSelectElement);
  const transfer = required(form, "[data-transfer]", HTMLElement);
  const choices = required(form, "[data-choices]", HTMLElement);
  destination.addEventListener("change", async () => {
    request?.abort();
    choices.replaceChildren();
    submit.disabled = true;
    progress.textContent = "";
    if (!destination.value) return;
    request = new AbortController();
    const signal = request.signal;
    const url = new URL(
      dialog.dataset.base + "/move/receivers",
      location.origin,
    );
    url.searchParams.set("destination", destination.value);
    progress.textContent = "Loading destination receivers…";
    try {
      const response = await fetch(url, {
        redirect: "error",
        signal: AbortSignal.any([signal, AbortSignal.timeout(15000)]),
      });
      if (
        !response.ok ||
        response.headers.get("X-Echo-Fragment") !== "move-receiver-choices"
      )
        throw new Error();
      const fragment = await response.text();
      if (signal.aborted) return;
      choices.innerHTML = fragment;
      progress.textContent = "";
      submit.disabled = false;
    } catch {
      if (!signal.aborted)
        progress.textContent =
          "Unable to load destination receivers. Choose the group again.";
    }
  });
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
          if (
            button.dataset.action === "assign" ||
            button.dataset.action === "move"
          )
            return input.dataset.managed === "true";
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
      pause.disabled = false;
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
      receiver.disabled = receiver.parentElement!.hidden = action !== "assign";
      cancel.textContent = "Cancel";
      destination.disabled = transfer.hidden = action !== "move";
      choices.replaceChildren();
      submit.disabled = action === "assign" || action === "move";
      if (action === "assign") void loadReceivers();
      dialog.showModal();
    });
  cancel.addEventListener("click", () => dialog.close());
  dialog.addEventListener("cancel", (event) => {
    if (busy) event.preventDefault();
  });
  dialog.addEventListener("close", () => {
    request?.abort();
    if (changed) location.reload();
  });
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (busy || submit.disabled) return;
    busy = submit.disabled = cancel.disabled = true;
    for (const field of form.querySelectorAll<
      HTMLInputElement | HTMLSelectElement
    >("input,select"))
      field.disabled = true;

    const failures: string[] = [];
    let done = 0;
    for (const input of selection) {
      const link = signalLink(input);
      const body = new URLSearchParams({ pause: pause.value });
      let url = link.pathname + "/" + action;
      if (action === "assign") {
        url = dialog.dataset.base + "/" + input.dataset.bulkId + "/assign";
        body.set("receiver", receiver.value);
      }
      if (action === "move") {
        url = dialog.dataset.base + "/move";
        body.set("id", input.dataset.bulkId!);
        body.set("destination", destination.value);
        for (const box of choices.querySelectorAll<HTMLInputElement>(
          "input[name=receiver]:checked",
        ))
          body.append("receiver", box.value);
      }
      try {
        const result = await fetch(url, {
          method: "POST",
          headers: {
            Accept: "application/json",
            "X-Echo-Form": "1",
            "X-Echo-Signal-ID": input.dataset.bulkId!,
          },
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
    busy = cancel.disabled = false;
    pause.disabled = false;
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
