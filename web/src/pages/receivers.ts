import { initTableTooltips } from "../components/table-tooltip";
import { required, optional, field as formField, target } from "../lib/dom";
import { object } from "../lib/api";
import { showToast } from "../components/toast";
import { initReceiverTemplates } from "./receiver-templates";

// Identify successful test requests without response bodies.
const HTTP_NO_CONTENT = 204;

// Initialize receiver editors and template presets.
export function initReceivers(): void {
  const tooltipArea = document.querySelector<HTMLElement>(
    "[data-receiver-actions]",
  );
  if (tooltipArea)
    initTableTooltips(tooltipArea, (button) => button.dataset.tooltip ?? "");
  const editor = optional(document, "#receiver-editor", HTMLDialogElement);
  if (editor) initEditor(editor);
  initTestDialog();
  initReceiverTemplates();

  // Handle the receiver dialog and preserve identity fields when switching kinds.
  function initEditor(editor: HTMLDialogElement) {
    const opener = document.querySelector("[data-open-receiver]");
    const kindSelectors = editor.querySelectorAll<HTMLSelectElement>(
      "[data-receiver-kind]",
    );

    opener?.addEventListener("click", () => {
      const path = opener.getAttribute("data-open-receiver");
      if (path) location.assign(path);
    });
    for (const kind of kindSelectors)
      kind.addEventListener("change", () => {
        const source = kind.form;
        const target = [
          ...editor.querySelectorAll<HTMLFormElement>("[data-kind]"),
        ].find((form) => form.dataset.kind === kind.value);
        if (!source || !target || source === target) return;
        for (const name of [
          "name",
          "description",
          "notify_on",
          "icon",
          "icon_data",
        ]) {
          formField(target, name).value = formField(source, name).value;
        }
        required(target, "[data-icon-picker]", HTMLElement).dispatchEvent(
          new Event("icon-sync"),
        );
        source.hidden = true;
        target.hidden = false;
        required(target, "[data-receiver-kind]", HTMLSelectElement).value =
          target.dataset.kind ?? "";
        kind.value = source.dataset.kind ?? "";
        required(target, "[data-receiver-kind]", HTMLSelectElement).focus();
      });
  }

  for (const group of document.querySelectorAll("[data-headers]")) {
    const rows = required(group, "[data-header-rows]", HTMLElement);
    const blank = required(group, "[data-header-template]", HTMLTemplateElement)
      .content.firstElementChild;
    group.addEventListener("click", (event) => {
      if (target(event)?.closest("[data-add-header]")) {
        const row = blank?.cloneNode(true);
        if (!(row instanceof HTMLElement)) return;
        rows.append(row);
        row.dispatchEvent(new Event("secret-input-added", { bubbles: true }));
        row.querySelector("input")?.focus();
      }
      if (target(event)?.closest("[data-remove-header]")) {
        target(event)?.closest(".header-row")?.remove();
      }
    });
  }
}

// Select a lifecycle event before sending a saved receiver test.
function initTestDialog(): void {
  const dialog = optional(document, "#receiver-test-dialog", HTMLDialogElement);
  if (!dialog) return;
  const event = required(dialog, "[data-test-event]", HTMLSelectElement);
  let selected: HTMLButtonElement | undefined;
  for (const button of document.querySelectorAll<HTMLButtonElement>(
    "[data-test-receiver]",
  )) {
    button.addEventListener("click", () => {
      if (button.disabled) return;
      selected = button;
      event.value = "missing";
      dialog.showModal();
    });
  }
  required(dialog, "[data-cancel-test]", HTMLButtonElement).addEventListener(
    "click",
    () => dialog.close(),
  );
  required(dialog, "[data-confirm-test]", HTMLButtonElement).addEventListener(
    "click",
    () => {
      if (!selected) return;
      const button = selected;
      dialog.close();
      void testReceiver(button, event.value);
    },
  );
}

// Send a test from the saved configuration without submitting or changing editor fields.
async function testReceiver(
  button: HTMLButtonElement,
  event: string,
): Promise<void> {
  const url = button.dataset.testReceiver;
  if (!url || button.disabled) return;
  const name = button.dataset.testReceiverName || "Receiver";
  // Modal dialogs occupy the top layer, above ordinary page-level notifications.
  const host =
    button.closest<HTMLDialogElement>("dialog[open]") ?? document.body;
  button.disabled = true;
  button.setAttribute("aria-busy", "true");

  try {
    const response = await fetch(url, {
      method: "POST",
      headers: { Accept: "application/json" },
      body: new URLSearchParams({ event }),
      redirect: "error",
    });
    if (response.status === HTTP_NO_CONTENT) {
      showToast(
        "success",
        "Test notification sent",
        `${name} accepted the test notification.`,
        host,
      );
      return;
    }
    const problem = response.headers
      .get("content-type")
      ?.includes("application/json")
      ? object(await response.json())
      : undefined;
    showToast(
      "error",
      `Test failed · ${name}`,
      typeof problem?.error === "string"
        ? problem.error
        : "Unable to send test.",
      host,
    );
  } catch {
    showToast(
      "error",
      `Test result unavailable · ${name}`,
      "Check the destination before retrying.",
      host,
    );
  } finally {
    button.disabled = false;
    button.removeAttribute("aria-busy");
  }
}
