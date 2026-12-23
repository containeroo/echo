import { initMetricEditor } from "./metric-editor";
import { pairEditor } from "../components/pair-editor";
import { required, optional } from "../lib/dom";
import { copySecret } from "../components/clipboard";

// Mirror the server-side signal label limit.
const MAX_LABELS_PER_SIGNAL = 32;

// Initialize receiver selection, signal authentication and alias controls.
export function initSignalForm(): void {
  const form = optional(document, ".signal-editor-form", HTMLFormElement);
  if (!form || form.querySelector(".inspection-fields")) return;
  initMetricEditor(form);
  const receivers = optional(form, ".receiver-choices", HTMLFieldSetElement);
  const count = optional(form, "[data-receiver-count]", HTMLOutputElement);
  if (receivers && count) {
    const choices = [
      ...receivers.querySelectorAll<HTMLInputElement>('input[name="receiver"]'),
    ];
    // Reflect the current native checkbox selection without changing form submission.
    const updateCount = () => {
      const selected = choices.filter((choice) => choice.checked).length;
      for (const choice of choices) {
        const row = choice.closest(".receiver-choice-row");
        const mute = row?.querySelector<HTMLInputElement>(
          'input[name="disabled_receiver"]',
        );
        if (!mute) continue;
        mute.disabled = !choice.checked;
        if (!choice.checked) mute.checked = false;
      }
      count.value = `${selected} of ${choices.length} receivers selected`;
    };
    receivers.addEventListener("change", updateCount);
    updateCount();
    count.hidden = false;
  }

  for (const editor of form.querySelectorAll<HTMLElement>(
    "[data-label-editor]",
  )) {
    pairEditor(editor, {
      rows: "[data-label-rows]",
      template: "[data-label-template]",
      add: "[data-add-label]",
      remove: "[data-remove-label]",
      key: '[name="label_key"]',
      value: '[name="label_value"]',
      limit: MAX_LABELS_PER_SIGNAL,
    });
  }
  // Show custom inputs only when an administrator chooses to replace a credential.
  for (const group of form.querySelectorAll("[data-signal-security]")) {
    const secure = optional(group, '[name="secure"]', HTMLInputElement);
    const options = optional(group, "[data-token-options]", HTMLElement);
    const action = required(group, "[data-secret-action]", HTMLSelectElement);
    const custom = required(group, "[data-custom-secret]", HTMLElement);
    const field = required(custom, "input", HTMLInputElement);
    const update = () => {
      const enabled = !secure || secure.checked;
      if (options) options.hidden = !enabled;
      action.disabled = !enabled;
      const showCustom = enabled && action.value === "custom";
      custom.hidden = !showCustom;
      field.disabled = !showCustom;
      field.required = showCustom;
    };
    secure?.addEventListener("change", update);
    action.addEventListener("change", update);
    update();

    const existing = optional(
      group,
      "[data-existing-secret]",
      HTMLInputElement,
    );
    const reveal = optional(group, "[data-reveal-secret]", HTMLButtonElement);
    const copy = optional(group, "[data-copy-secret]", HTMLButtonElement);
    if (existing && reveal)
      reveal.addEventListener("click", () => {
        existing.type = existing.type === "password" ? "text" : "password";
        reveal.textContent =
          existing.type === "password" ? "Show key" : "Hide key";
      });
    if (existing && copy)
      copy.addEventListener("click", () => copySecret(existing, copy));
  }

  // Keep the optional readable ping address synchronized with the submitted mode.
  for (const group of form.querySelectorAll("[data-ping-address]")) {
    const toggle = required(group, '[name="custom_ping"]', HTMLInputElement);
    const options = required(group, "[data-ping-alias]", HTMLElement);
    const field = required(options, '[name="ping_alias"]', HTMLInputElement);
    const auto = optional(group, '[name="ping_alias_auto"]', HTMLInputElement);
    let suggesting = field.value === "";
    if (auto) auto.value = suggesting ? "on" : "off";
    const title = field.form?.querySelector<HTMLInputElement>('[name="title"]');
    const suggest = () => {
      if (!suggesting || !toggle.checked || !title) return;
      field.value = title.value.trim() ? suggestPingAlias(title.value) : "";
    };
    title?.addEventListener("input", suggest);
    field.addEventListener("input", () => {
      suggesting = false;
      if (auto) auto.value = "off";
    });
    suggest();
    const update = () => {
      options.hidden = !toggle.checked;
      field.disabled = !toggle.checked;
      field.required = toggle.checked;
    };
    toggle.addEventListener("change", () => {
      update();
      if (toggle.checked) {
        suggest();
        field.focus();
      }
    });
    update();
  }
}

// Match the server's lowercase ASCII name normalization and length limit.
function suggestPingAlias(name: string): string {
  let slug = "";
  for (const character of name) {
    const valid = isASCIIAlphanumeric(character);
    if (valid) slug += character.toLowerCase();
    else if (slug && !slug.endsWith("-")) slug += "-";
    if (slug.length === 32) break;
  }
  // The length limit can leave a trailing separator; aliases must end with a letter or digit.
  if (slug.endsWith("-")) slug = slug.slice(0, -1);
  return slug || "signal";
}

// Accept the same ASCII letters and digits as the server's slug generator.
function isASCIIAlphanumeric(character: string): boolean {
  return (
    character.length === 1 &&
    ((character >= "A" && character <= "Z") ||
      (character >= "a" && character <= "z") ||
      (character >= "0" && character <= "9"))
  );
}
