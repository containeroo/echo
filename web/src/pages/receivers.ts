import { required, optional, field as formField, target } from "../lib/dom";
import { object } from "../lib/api";
import { showToast } from "../components/toast";
import { initReceiverTemplates } from "./receiver-templates";

// Identify successful test requests without response bodies.
const HTTP_NO_CONTENT = 204;

// Initialize receiver editors, template presets and logo pickers.
export function initReceivers(): void {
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
    if (editor.hasAttribute("data-editing")) {
      editor.addEventListener("close", () => {
        const list = editor.dataset.receiverList;
        if (list) location.replace(list);
      });
      editor.showModal();
    }
    for (const button of editor?.querySelectorAll("[data-close-receiver]") ??
      []) {
      button.addEventListener("click", () => editor.close());
    }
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
        required(target, "[data-receiver-icon]", HTMLElement).dispatchEvent(
          new Event("receiver-icon-sync"),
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

  // Use only server-rendered image elements; never treat a submitted icon name as HTML.
  for (const field of document.querySelectorAll<HTMLElement>(
    "[data-receiver-icon]",
  )) {
    const value = required(field, "[data-icon-value]", HTMLInputElement);
    const uploadData = required(field, "[data-icon-data]", HTMLInputElement);
    const upload = required(field, "[data-icon-upload]", HTMLInputElement);
    const uploadStatus = required(
      field,
      "[data-icon-upload-status]",
      HTMLElement,
    );
    const toggle = required(field, "[data-icon-toggle]", HTMLButtonElement);
    const panel = required(field, "[data-icon-panel]", HTMLElement);
    const search = required(field, "[data-icon-search]", HTMLInputElement);
    const preview = required(field, "[data-icon-preview]", HTMLElement);
    const label = required(field, "[data-icon-label]", HTMLElement);
    const choices = Array.from(
      field.querySelectorAll<HTMLElement>("[data-icon-choice]"),
    );
    const receiverKind = field.closest("form")?.dataset.kind;
    const fallback = required(
      field,
      `[data-icon-default-${receiverKind}]`,
      HTMLTemplateElement,
    );
    const defaultChoice = choices[0];
    if (!defaultChoice) continue;
    required(defaultChoice, "[data-icon-image]", HTMLElement).replaceChildren(
      fallback.content.cloneNode(true),
    );

    const savedIcon = value.value;
    const savedPreview = Array.from(preview.childNodes, (node) =>
      node.cloneNode(true),
    );
    let generation = 0;
    let pending = false;

    function updateSelection(name: string) {
      if (name === "custom" && (uploadData.value || savedIcon === "custom")) {
        value.value = "custom";
        if (uploadData.value) {
          const image = document.createElement("img");
          image.alt = "";
          image.src = uploadData.value;
          preview.replaceChildren(image);
        } else {
          preview.replaceChildren(
            ...savedPreview.map((node) => node.cloneNode(true)),
          );
        }
        label.textContent = "Custom icon";
        toggle.setAttribute("aria-label", "Choose service logo: Custom icon");
        for (const choice of choices)
          choice.setAttribute("aria-pressed", "false");
        return;
      }
      generation++;
      pending = false;
      uploadData.value = "";
      upload.value = "";
      uploadStatus.textContent = "";
      const selected =
        choices.find((choice) => choice.dataset.iconChoice === name) ??
        defaultChoice;
      if (!selected) return;
      // Keep an unavailable saved identifier visible until the user explicitly changes it.
      if (
        name &&
        savedIcon === name &&
        !choices.some((choice) => choice.dataset.iconChoice === name)
      ) {
        value.value = name;
        preview.replaceChildren(
          ...savedPreview.map((node) => node.cloneNode(true)),
        );
        label.textContent = "Unavailable icon";
        toggle.setAttribute(
          "aria-label",
          "Choose service logo: Unavailable icon",
        );
        for (const choice of choices)
          choice.setAttribute("aria-pressed", "false");
        return;
      }
      value.value = selected.dataset.iconChoice ?? "";
      preview.replaceChildren(
        ...Array.from(
          required(selected, "[data-icon-image]", HTMLElement).childNodes,
          (node) => node.cloneNode(true),
        ),
      );
      label.textContent = selected.dataset.iconName || "Default icon";
      toggle.setAttribute(
        "aria-label",
        `Choose service logo: ${label.textContent}`,
      );
      for (const choice of choices)
        choice.setAttribute("aria-pressed", String(choice === selected));
    }

    function filterIcons() {
      const term = search.value.trim().toLowerCase();
      let count = 0;
      for (const choice of choices) {
        choice.hidden =
          !`${choice.dataset.iconChoice} ${choice.dataset.iconName || "default"}`
            .toLowerCase()
            .includes(term);
        if (!choice.hidden) count++;
      }
      required(field, "[data-icon-empty]", HTMLElement).hidden = count !== 0;
    }

    function setPickerOpen(open: boolean) {
      panel.hidden = !open;
      toggle.setAttribute("aria-expanded", String(open));
      if (open) {
        search.value = "";
        filterIcons();
        search.focus();
      }
    }

    upload.addEventListener("change", async () => {
      const file = upload.files?.[0];
      if (!file) return;
      const current = ++generation;
      pending = true;
      uploadStatus.textContent = "Preparing image…";
      try {
        const data = await prepareReceiverImage(file);
        if (current !== generation) return;
        uploadData.value = data;
        updateSelection("custom");
        uploadStatus.textContent = `${file.name} · Save to apply`;
        setPickerOpen(false);
        toggle.focus();
      } catch (error) {
        if (current !== generation) return;
        uploadStatus.textContent =
          error instanceof Error ? error.message : "Unable to read image.";
        upload.value = "";
      } finally {
        if (current === generation) pending = false;
      }
    });
    field.closest("form")?.addEventListener(
      "submit",
      (event) => {
        if (!pending) return;
        event.preventDefault();
        event.stopImmediatePropagation();
        uploadStatus.textContent = "Wait for the image to finish preparing.";
        setPickerOpen(true);
      },
      true,
    );
    updateSelection(value.value);
    field.addEventListener("receiver-icon-sync", () =>
      updateSelection(value.value),
    );
    toggle.addEventListener("click", () =>
      setPickerOpen(Boolean(panel.hidden)),
    );
    document.addEventListener("click", (event) => {
      if (panel.hidden) return;
      if (event.target instanceof Node && !field.contains(event.target))
        setPickerOpen(false);
    });
    search.addEventListener("input", filterIcons);
    field.addEventListener("keydown", (event) => {
      if (event.key !== "Escape" || panel.hidden) return;
      event.preventDefault();
      event.stopPropagation();
      setPickerOpen(false);
      toggle.focus();
    });
    for (const choice of choices)
      choice.addEventListener("click", () => {
        updateSelection(choice.dataset.iconChoice ?? "");
        setPickerOpen(false);
        toggle.focus();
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

// Prepare an image for an ordinary receiver form submission; the server validates all bytes.
async function prepareReceiverImage(file: File): Promise<string> {
  const maxSize = 1024 * 1024;
  const extension = file.name.split(".").pop()?.toLowerCase();
  const svg = extension === "svg" || file.type === "image/svg+xml";
  if (file.size === 0 || file.size > (svg ? 256 * 1024 : maxSize))
    throw new Error(
      svg ? "SVG must be at most 256 KiB." : "Image must be at most 1 MiB.",
    );
  if (svg)
    return readReceiverImage(new Blob([file], { type: "image/svg+xml" }));
  if (extension === "webp" || file.type === "image/webp") {
    const bitmap = await createImageBitmap(file);
    try {
      if (bitmap.width > 2048 || bitmap.height > 2048)
        throw new Error("Image dimensions must not exceed 2048 × 2048.");
      const scale = Math.min(1, 128 / Math.max(bitmap.width, bitmap.height));
      const canvas = document.createElement("canvas");
      canvas.width = Math.max(1, Math.round(bitmap.width * scale));
      canvas.height = Math.max(1, Math.round(bitmap.height * scale));
      const context = canvas.getContext("2d");
      if (!context) throw new Error("Unable to convert WebP.");
      context.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
      return canvas.toDataURL("image/png");
    } finally {
      bitmap.close();
    }
  }
  const type =
    extension === "png" || file.type === "image/png"
      ? "image/png"
      : extension === "jpg" ||
          extension === "jpeg" ||
          file.type === "image/jpeg"
        ? "image/jpeg"
        : "";
  if (!type) throw new Error("Choose an SVG, PNG, JPEG or WebP image.");
  return readReceiverImage(new Blob([file], { type }));
}

// Read a locally chosen image as a form-safe data URL without injecting markup.
function readReceiverImage(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () =>
      typeof reader.result === "string"
        ? resolve(reader.result)
        : reject(new Error("Unable to read image."));
    reader.onerror = () => reject(new Error("Unable to read image."));
    reader.readAsDataURL(file);
  });
}
