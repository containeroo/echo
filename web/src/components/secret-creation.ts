import { object } from "../lib/api";
import { markPristine } from "./unsaved";

import type { SecretCatalog } from "./secret-catalog";

type Editor = {
  mode: string;
  search: HTMLInputElement;
  close(): void;
  insert(name: string): void;
  focus(): void;
};

export function secretCreation(
  createDialog: HTMLDialogElement | undefined | null,
  catalog: SecretCatalog,
) {
  const createForm = createDialog?.querySelector<HTMLFormElement>(
    "[data-inline-secret]",
  );
  let creatingFor: Editor | undefined;
  // Preserve the original insertion range while the nested creation dialog is open.
  function openCreation(editor: Editor): void {
    if (!createDialog || !createForm || createDialog.open) return;
    creatingFor = editor;
    const name = createForm.elements.namedItem("name");
    createForm.reset();
    createForm.dispatchEvent(new Event("editor-discard"));
    const alert = createForm.querySelector("[data-secret-create-error]");
    if (alert) alert.textContent = "";
    if (name instanceof HTMLInputElement && editor.mode === "auto")
      name.value = editor.search.value;
    markPristine(createForm);
    editor.close();
    createDialog.showModal();
    if (name instanceof HTMLInputElement) name.focus();
  }

  if (createForm && createDialog) {
    const form = createForm;
    const dialog = createDialog;
    const submit = form.querySelector<HTMLButtonElement>(
      'button[type="submit"]',
    );
    const alert = form.querySelector<HTMLElement>("[data-secret-create-error]");
    form.addEventListener("submit", async (event) => {
      event.preventDefault();
      if (
        !creatingFor ||
        !submit ||
        !alert ||
        form.getAttribute("aria-busy") === "true"
      )
        return;
      const fields = new FormData(form);
      const name = String(fields.get("name") ?? "");
      const source = String(fields.get("source") ?? "encrypted");
      form.setAttribute("aria-busy", "true");
      submit.disabled = true;
      form.inert = true;
      alert.textContent = "";
      try {
        const response = await fetch(form.action, {
          method: "POST",
          headers: { Accept: "application/json" },
          redirect: "error",
          body: new URLSearchParams(
            Array.from(fields, ([key, value]) => [key, String(value)]),
          ),
        });
        if (response.status !== 204) {
          const problem = response.headers
            .get("content-type")
            ?.includes("application/json")
            ? object(await response.json())
            : undefined;
          alert.textContent =
            typeof problem?.error === "string"
              ? problem.error
              : "Unable to create secret.";
          return;
        }
        catalog.add(name, source);
        const editor = creatingFor;
        creatingFor = undefined;
        form.reset();
        markPristine(form);
        dialog.close();
        editor.insert(name);
        void catalog.refresh();
      } catch {
        alert.textContent =
          "Could not reach Echo. Check whether the secret was created before retrying.";
      } finally {
        form.inert = false;
        form.removeAttribute("aria-busy");
        submit.disabled = false;
      }
    });
    dialog.addEventListener("close", () => {
      // Do not reset a newly reopened dialog from an earlier queued close event.
      if (dialog.open) return;
      form.reset();
      form.dispatchEvent(new Event("editor-discard"));
      markPristine(form);
      if (creatingFor) creatingFor.focus();
      creatingFor = undefined;
    });
  }
  if (createDialog) {
    window.addEventListener("focus", () => void catalog.refresh());
    document.addEventListener("visibilitychange", () => {
      if (!document.hidden) void catalog.refresh();
    });
  }

  return openCreation;
}
