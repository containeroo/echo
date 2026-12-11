import { markPristine } from "../components/unsaved";
import { required, optional, field as formField } from "../lib/dom";
import { object } from "../lib/api";
import { bindEnvironmentPolicy } from "../components/environment-policy";

// Initialize secret creation and reveal-on-demand editors.
export function initSecrets(): void {
  // Explain the selected source and clear the previous value when switching providers.
  for (const form of document.querySelectorAll<HTMLFormElement>(
    "[data-secret-form]:not([data-secret-edit])",
  )) {
    const source = optional(form, "[data-secret-source]", HTMLSelectElement);
    const field = required(form, '[name="value"]', HTMLInputElement);
    if (source && field) {
      const validateBinding = bindEnvironmentPolicy(
        form,
        field,
        source.dataset.environmentPolicyUrl,
        () => source.value === "env",
      );
      const updateSource = () => {
        field.type = source.value === "encrypted" ? "password" : "text";
        const label = required(form, "[data-secret-value-label]", HTMLElement);
        const hint = required(form, "[data-secret-source-hint]", HTMLElement);
        const options: Record<
          "encrypted" | "env" | "file",
          [string, string, string]
        > = {
          encrypted: [
            "Value",
            "Stored encrypted in PostgreSQL. Authorized editors can reveal it on demand.",
            "",
          ],
          env: [
            "Environment variable",
            "Use an environment variable available to Echo. Application and reserved system variables are blocked.",
            "WEBHOOK_TOKEN",
          ],
          file: [
            "Mounted filename",
            "Files must be in /run/echo-secrets. Use a filename, not a path.",
            "slack-token",
          ],
        };
        [label.textContent, hint.textContent, field.placeholder] =
          options[source.value as keyof typeof options] ?? options.encrypted;
        validateBinding();
      };
      source.addEventListener("change", () => {
        field.value = "";
        updateSource();
      });
      form.addEventListener("editor-discard", updateSource);
    }
    form.closest("dialog")?.addEventListener("close", () => {
      form.reset();
      form.dispatchEvent(new Event("editor-discard"));
      markPristine(form);
    });
  }

  // Fetch stored credentials only on explicit request; discard them when the dialog closes.
  for (const form of document.querySelectorAll<HTMLFormElement>(
    "[data-secret-edit]",
  )) {
    const dialog = form.closest("dialog");
    if (!dialog) continue;
    const fields = required(form, "[data-secret-edit-fields]", HTMLElement);
    const field = formField(form, "value");
    if (!(
      field instanceof HTMLInputElement || field instanceof HTMLTextAreaElement
    ))
      continue;
    const load = required(form, "[data-secret-load]", HTMLButtonElement);
    const replace = required(form, "[data-secret-replace]", HTMLButtonElement);
    const copy = required(form, "[data-secret-copy]", HTMLButtonElement);
    const copyLabel = required(copy, "[data-action-label]", HTMLElement);
    const save = required(form, 'button[type="submit"]', HTMLButtonElement);
    const hint = required(form, "[data-secret-edit-hint]", HTMLElement);
    const initialHint = hint.textContent;
    let pending: AbortController | undefined;
    const validateBinding = bindEnvironmentPolicy(
      form,
      field,
      form.dataset.environmentPolicyUrl,
      () => true,
    );

    const reset = () => {
      pending?.abort();
      pending = undefined;
      field.value = "";
      field.disabled = true;
      validateBinding();
      fields.hidden = true;
      save.disabled = true;
      load.disabled = false;
      replace.disabled = false;
      hint.textContent = initialHint;
      copyLabel.textContent = "Copy";
      markPristine(form);
    };
    const show = (value: string) => {
      field.value = value;
      field.disabled = false;
      validateBinding();
      fields.hidden = false;
      hint.textContent = "Changes take effect after saving.";
      save.disabled = false;
      markPristine(form);
      field.focus();
    };

    load.addEventListener("click", async () => {
      reset();
      const request = new AbortController();
      pending = request;
      load.disabled = true;
      replace.disabled = true;
      hint.textContent = "Loading…";
      try {
        const result = await fetch(form.action, {
          method: "POST",
          headers: { Accept: "application/json" },
          body: new URLSearchParams({
            operation: "reveal",
            name: formField(form, "name").value,
          }),
          cache: "no-store",
          redirect: "error",
          signal: request.signal,
        });
        if (!result.ok) throw new Error("Secret unavailable");
        const data = object(await result.json());
        if (typeof data?.value !== "string")
          throw new Error("Invalid response");
        if (pending === request && dialog.open) show(data.value);
      } catch {
        if (pending === request && dialog.open)
          hint.textContent =
            "Unable to load the stored value. Check your access and try again.";
      } finally {
        if (pending === request) {
          pending = undefined;
          load.disabled = false;
          replace.disabled = false;
        }
      }
    });
    replace.addEventListener("click", () => {
      reset();
      show("");
    });
    required(form, "[data-secret-hide]", HTMLButtonElement).addEventListener(
      "click",
      () => {
        reset();
        load.focus();
      },
    );
    copy.addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(field.value);
        if (dialog.open && !fields.hidden) copyLabel.textContent = "Copied";
      } catch {
        if (dialog.open && !fields.hidden) {
          field.focus();
          field.select();
          copyLabel.textContent = "Select and copy";
        }
      }
    });
    dialog.addEventListener("close", reset);
    window.addEventListener("pagehide", reset);
  }
}
