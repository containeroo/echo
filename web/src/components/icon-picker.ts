import { required } from "../lib/dom";
import { initTableTooltips } from "./table-tooltip";

// Share icon selection and upload handling across group and receiver forms.
export function initIconPickers(): void {
  // Use only server-rendered image elements; never treat a submitted icon name as HTML.
  for (const field of document.querySelectorAll<HTMLElement>(
    "[data-icon-picker]",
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
    const search = field.querySelector<HTMLInputElement>("[data-icon-search]");
    const preview = required(field, "[data-icon-preview]", HTMLElement);
    const label = required(field, "[data-icon-label]", HTMLElement);
    const choices = Array.from(
      field.querySelectorAll<HTMLElement>("[data-icon-choice]"),
    );
    const kind = field.closest("form")?.dataset.kind;
    const defaultChoice = choices[0];
    if (!defaultChoice) continue;
    if (kind !== "group") {
      const fallback = required(
        field,
        `[data-icon-default-${kind}]`,
        HTMLTemplateElement,
      );
      required(defaultChoice, "[data-icon-image]", HTMLElement).replaceChildren(
        fallback.content.cloneNode(true),
      );
    }

    const action = toggle.getAttribute("aria-label");
    const color = field
      .closest("form")
      ?.querySelector<HTMLElement>("[data-icon-color]");
    if (color) initIconColor(field, color);

    const savedIcon = value.value;
    const savedPreview = Array.from(preview.childNodes, (node) =>
      node.cloneNode(true),
    );
    let generation = 0;
    let pending = false;

    function updateSelection(name: string) {
      if (color) {
        color.hidden = name === "custom";
        required(color, "[name=icon_color]", HTMLInputElement).disabled =
          color.hidden;
      }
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
        toggle.setAttribute("aria-label", `${action}: Custom icon`);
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
        toggle.setAttribute("aria-label", `${action}: Unavailable icon`);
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
      toggle.setAttribute("aria-label", `${action}: ${label.textContent}`);
      for (const choice of choices)
        choice.setAttribute("aria-pressed", String(choice === selected));
    }

    function filterIcons() {
      if (!search) return;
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
      if (open && !search) {
        panel.querySelector<HTMLElement>('[aria-pressed="true"]')?.focus();
      }
      if (open && search) {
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
        const data = await prepareIconImage(file);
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
    field.addEventListener("icon-sync", () => updateSelection(value.value));
    toggle.addEventListener("click", () =>
      setPickerOpen(Boolean(panel.hidden)),
    );
    document.addEventListener("click", (event) => {
      if (panel.hidden) return;
      if (event.target instanceof Node && !field.contains(event.target))
        setPickerOpen(false);
    });
    search?.addEventListener("input", filterIcons);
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

// Prepare an image for an ordinary form submission; the server validates all bytes.
async function prepareIconImage(file: File): Promise<string> {
  const maxSize = 1024 * 1024;
  const extension = file.name.split(".").pop()?.toLowerCase();
  const svg = extension === "svg" || file.type === "image/svg+xml";
  if (file.size === 0 || file.size > (svg ? 256 * 1024 : maxSize))
    throw new Error(
      svg ? "SVG must be at most 256 KiB." : "Image must be at most 1 MiB.",
    );
  if (svg) return readIconImage(new Blob([file], { type: "image/svg+xml" }));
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
  return readIconImage(new Blob([file], { type }));
}

// Read a locally chosen image as a form-safe data URL without injecting markup.
function readIconImage(file: Blob): Promise<string> {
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

// Preview the color on built-in group symbols.
function initIconColor(field: HTMLElement, controls: HTMLElement): void {
  const swatch = required(controls, "input[type=color]", HTMLInputElement);
  const value = required(controls, "[name=icon_color]", HTMLInputElement);
  const reset = required(controls, "[data-reset-color]", HTMLButtonElement);
  const theme = getComputedStyle(field).color;
  const rgb = theme.match(/\d+/g)?.slice(0, 3);
  const fallback =
    rgb?.length === 3
      ? "#" +
        rgb.map((part) => Number(part).toString(16).padStart(2, "0")).join("")
      : swatch.defaultValue;

  function apply(color: string): void {
    value.value = color;
    swatch.value = color || fallback;
    reset.setAttribute("aria-disabled", String(!color));
    for (const symbol of field.querySelectorAll("[data-group-symbol]"))
      symbol.setAttribute("stroke", color || "currentColor");
  }

  initTableTooltips(controls, (button) => button.dataset.tooltip ?? "");
  swatch.addEventListener("input", () => apply(swatch.value));
  reset.addEventListener("click", () => {
    if (!value.value) return;
    apply("");
    swatch.focus();
  });
  apply(value.value);
}
