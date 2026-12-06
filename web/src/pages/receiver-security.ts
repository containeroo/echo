import { required, optional } from "../lib/dom";
import { copySecret } from "../components/clipboard";

// Initialize optional receiver signing controls.
export function initReceiverSecurity(): void {
  // Keep the receiver's submitted key action synchronized with its inline controls.
  for (const group of document.querySelectorAll("[data-receiver-security]")) {
    const action = required(group, "[data-signing-action]", HTMLInputElement);
    const add = required(group, "[data-add-signing-key]", HTMLButtonElement);
    const options = required(group, "[data-signing-options]", HTMLElement);
    const saved = required(group, "[data-saved-signing-key]", HTMLElement);
    const replacement = required(group, "[data-new-signing-key]", HTMLElement);
    const mode = required(group, "[data-signing-mode]", HTMLSelectElement);
    const generated = required(
      group,
      "[data-generated-signing-key]",
      HTMLElement,
    );
    const custom = required(group, "[data-custom-secret]", HTMLElement);
    const field = required(custom, "input", HTMLInputElement);
    const existing = optional(
      group,
      "[data-existing-secret]",
      HTMLInputElement,
    );
    const reveal = optional(group, "[data-reveal-secret]", HTMLButtonElement);
    const copy = optional(group, "[data-copy-secret]", HTMLButtonElement);

    const revealLabel = reveal?.querySelector("[data-action-label]");
    const copyLabel = copy?.querySelector("[data-action-label]");
    const showIcon = reveal?.querySelector<HTMLElement>("[data-signing-show]");
    const hideIcon = reveal?.querySelector<HTMLElement>("[data-signing-hide]");

    const updateRevealLabel = (): void => {
      if (!existing) return;
      const visible = existing.type !== "password";
      if (revealLabel)
        revealLabel.textContent = visible ? "Hide key" : "Show key";
      if (showIcon) showIcon.hidden = visible;
      if (hideIcon) hideIcon.hidden = !visible;
    };

    const update = (next: string) => {
      action.value = next;
      action.dispatchEvent(new Event("change", { bubbles: true }));
      const enabled = next !== "disabled";
      const replacing = next === "generate" || next === "custom";
      add.hidden = enabled;
      options.hidden = !enabled;
      saved.hidden = next !== "keep";
      replacement.hidden = !replacing;
      mode.disabled = !replacing;
      if (replacing) mode.value = next;
      generated.hidden = next !== "generate";
      custom.hidden = next !== "custom";
      field.disabled = next !== "custom";
      field.required = next === "custom";
      if (next !== "custom") field.value = "";
      field.dispatchEvent(new Event("secret-input-refresh"));
      if (existing && reveal && copy) {
        existing.type = "password";
        updateRevealLabel();
        if (copyLabel) copyLabel.textContent = "Copy key";
      }
    };

    add.addEventListener("click", () => {
      update("generate");
      mode.focus();
    });
    required(
      group,
      "[data-remove-signing-key]",
      HTMLButtonElement,
    ).addEventListener("click", () => {
      update("disabled");
      add.focus();
    });
    optional(
      group,
      "[data-regenerate-signing-key]",
      HTMLButtonElement,
    )?.addEventListener("click", () => {
      update("generate");
      mode.focus();
    });
    optional(
      group,
      "[data-replace-signing-key]",
      HTMLButtonElement,
    )?.addEventListener("click", () => {
      update("custom");
      field.focus();
    });
    optional(
      group,
      "[data-keep-signing-key]",
      HTMLButtonElement,
    )?.addEventListener("click", () => {
      update("keep");
      reveal?.focus();
    });
    mode.addEventListener("change", () => update(mode.value));
    if (existing && reveal)
      reveal.addEventListener("click", () => {
        existing.type = existing.type === "password" ? "text" : "password";
        updateRevealLabel();
      });
    if (existing && copy)
      copy.addEventListener("click", async () => {
        await copySecret(existing, copy);
        updateRevealLabel();
      });
    update(action.value);
  }
}
