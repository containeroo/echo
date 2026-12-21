import {
  presetVariables,
  readPresetMetadata,
  variables,
} from "../components/preset-variables";
import { field, required } from "../lib/dom";
import { object } from "../lib/api";

// Read a string from trusted, server-rendered preset metadata.
function text(value: unknown): string {
  return typeof value === "string" ? value : "";
}

// Read a selected preset without treating its content as markup.
function selectedPreset(
  picker: HTMLSelectElement,
): Record<string, unknown> | undefined {
  const value = picker.selectedOptions[0]?.dataset.presetConfig;
  if (!value) return undefined;
  try {
    return object(JSON.parse(value));
  } catch {
    return undefined;
  }
}

// Update a form value and synchronize any enhanced secret input.
function setField(form: HTMLFormElement, name: string, value: string): void {
  const input = field(form, name);
  input.value = value;
  input.dispatchEvent(new Event("secret-input-refresh"));
}

// Initialize editable template presets, variable rows and response validation.
export function initReceiverTemplates(): void {
  for (const form of document.querySelectorAll<HTMLFormElement>(
    "#receiver-editor form[data-kind]:not([data-inspect])",
  )) {
    initTemplateFields(form);
    if (form.dataset.kind === "webhook") initResponseFields(form);
  }
}

// Initialize template fields independently for each receiver kind.
function initTemplateFields(form: HTMLFormElement): void {
  const picker = required(form, "[data-preset]", HTMLSelectElement);
  const description = required(form, "[data-preset-description]", HTMLElement);
  const apply = required(form, "[data-apply-preset]", HTMLButtonElement);
  const applied = required(form, "[data-applied-preset]", HTMLElement);
  const presetID = field(form, "preset");
  picker.value = [...picker.options].some(
    (option) => option.value === presetID.value,
  )
    ? presetID.value
    : "";
  const editor = presetVariables(
    form,
    readPresetMetadata(selectedPreset(picker)),
  );

  // Keep browsing a different preset separate from the applied schema and saved values.
  function describePreset(): void {
    const selected = selectedPreset(picker);
    description.textContent = text(selected?.description);
    description.hidden = !description.textContent;
    apply.disabled = !selected;
    let savedName = presetID.value;
    try {
      savedName =
        readPresetMetadata(JSON.parse(field(form, "preset_metadata").value))
          ?.name || savedName;
    } catch {
      /* Older receivers may not have a snapshot. */
    }
    const installed = [...picker.options].some(
      (option) => option.value === presetID.value,
    );
    const changedSelection = picker.value !== presetID.value;
    applied.hidden =
      !savedName ||
      (installed && !changedSelection && savedName === text(selected?.name));
    applied.textContent = savedName
      ? `Applied preset: ${savedName}${!installed ? " (no longer installed)" : ""}${changedSelection && picker.value ? " · Select Apply preset to change it." : ""}`
      : "";
  }
  picker.addEventListener("change", describePreset);
  describePreset();

  const refreshPreview = initPreview(form);
  apply.addEventListener("click", () => {
    const preset = selectedPreset(picker);
    if (!preset) return;
    if (
      !window.confirm(
        "Apply preset defaults? This replaces templates, variables and any supplied connection settings. Review credentials and destination before saving.",
      )
    )
      return;
    setField(form, "preset", text(preset.id));
    setField(form, "title", text(preset.title));
    setField(form, "body", text(preset.body));
    if (text(preset.icon)) {
      setField(form, "icon", text(preset.icon));
      required(form, "[data-receiver-icon]", HTMLElement).dispatchEvent(
        new Event("receiver-icon-sync"),
      );
    }
    const metadata = readPresetMetadata(preset);
    if (metadata) editor.apply(metadata);
    describePreset();
    if (form.dataset.kind === "webhook")
      applyWebhook(form, object(preset.webhook) ?? {});
    if (form.dataset.kind === "email")
      applyEmail(form, object(preset.email) ?? {});
    required(form, "[data-connection-section]", HTMLDetailsElement).open = true;
    required(form, "[data-variable-section]", HTMLDetailsElement).open = true;
    updateSummaries(form);
    refreshPreview();
  });
  form.addEventListener("input", () => updateSummaries(form));
  form.addEventListener("change", () => updateSummaries(form));
  updateSummaries(form);
}

// Copy webhook defaults, clearing old headers to avoid forwarding previous credentials.
function applyWebhook(
  form: HTMLFormElement,
  config: Record<string, unknown>,
): void {
  if (text(config.url)) setField(form, "url", text(config.url));
  setField(form, "method", text(config.method) || "POST");
  const rows = required(form, "[data-header-rows]", HTMLElement);
  const blank = required(form, "[data-header-template]", HTMLTemplateElement)
    .content.firstElementChild;
  rows.replaceChildren();
  for (const [name, value] of Object.entries(object(config.headers) ?? {})) {
    const row = blank?.cloneNode(true);
    if (!(row instanceof HTMLElement)) continue;
    required(row, '[name="header_name"]', HTMLInputElement).value = name;
    required(row, '[name="header_value"]', HTMLInputElement).value =
      text(value);
    rows.append(row);
    row.dispatchEvent(new Event("secret-input-added", { bubbles: true }));
  }
  const rule = object(config.response);
  const json = object(rule?.json);
  const match = object(rule?.text);
  setField(
    form,
    "response_codes",
    Array.isArray(rule?.status_codes) ? rule.status_codes.join(", ") : "",
  );
  setField(form, "response_mode", json ? "json" : match ? "text" : "none");
  setField(form, "response_pointer", text(json?.pointer));
  setField(
    form,
    "response_equals",
    json && "equals" in json ? JSON.stringify(json.equals) : "",
  );
  setField(form, "response_error_pointer", text(json?.error_pointer));
  setField(
    form,
    "response_operator",
    match && "contains" in match ? "contains" : "equals",
  );
  setField(form, "response_text", text(match?.contains ?? match?.equals));
  field(form, "response_mode").dispatchEvent(new Event("change"));
}

// Copy explicitly supplied SMTP defaults without changing credentials.
function applyEmail(
  form: HTMLFormElement,
  config: Record<string, unknown>,
): void {
  if (text(config.host) && text(config.host) !== field(form, "host").value) {
    setField(form, "user", "");
    setField(form, "password", "");
  }
  for (const name of ["host", "tls", "from"]) {
    if (text(config[name])) setField(form, name, text(config[name]));
  }
  if (typeof config.port === "number" && config.port > 0)
    setField(form, "port", String(config.port));
  if (Array.isArray(config.to) && config.to.length)
    setField(form, "to", config.to.join(", "));
}

// Show only the currently selected body matcher.
function initResponseFields(form: HTMLFormElement): void {
  const mode = field(form, "response_mode");
  const update = () => {
    for (const panel of form.querySelectorAll<HTMLElement>(
      "[data-response-fields]",
    )) {
      panel.hidden = panel.dataset.responseFields !== mode.value;
    }
  };
  mode.addEventListener("change", update);
  update();
}

// Summarize configuration without displaying destination URLs or credentials.
function updateSummaries(form: HTMLFormElement): void {
  const webhook = form.dataset.kind === "webhook";
  required(form, "[data-connection-summary]", HTMLElement).textContent = webhook
    ? `${field(form, "method").value} · ${field(form, "url").value ? "Destination configured" : "Set destination"}`
    : `SMTP · ${field(form, "host").value ? "Host configured" : "Set host"}`;
  required(form, "[data-template-summary]", HTMLElement).textContent =
    field(form, "title").value || field(form, "body").value
      ? "Custom content"
      : "Default content";
  if (!webhook) return;
  const codes = field(form, "response_codes").value.trim();
  const mode = field(form, "response_mode").value;
  const matcher =
    mode === "json" ? " · JSON match" : mode === "text" ? " · Text match" : "";
  required(form, "[data-response-summary]", HTMLElement).textContent =
    `${codes ? "Custom HTTP statuses" : "HTTP 2xx"}${matcher}`;
  required(form, "[data-signing-summary]", HTMLElement).textContent =
    field(form, "key_action").value === "disabled" ? "Disabled" : "Configured";
}

// Preview only template fields, without submitting connection settings.
function initPreview(form: HTMLFormElement): () => void {
  const section = required(form, "[data-template-preview]", HTMLElement);
  const details = section.closest("details");
  const result = required(section, "[data-preview-result]", HTMLElement);
  const output = required(section, "[data-preview-output]", HTMLElement);
  const event = required(section, "[data-preview-event]", HTMLSelectElement);
  const test = required(section, "[data-preview-test]", HTMLInputElement);
  let timer: number | undefined;
  let pending: AbortController | undefined;

  // Invalidate stale requests immediately, even during the debounce interval.
  function refresh(delay = 0): void {
    window.clearTimeout(timer);
    pending?.abort();
    if (!details?.open) return;
    timer = window.setTimeout(() => void render(), delay);
  }

  details?.addEventListener("toggle", () => refresh());
  event.addEventListener("change", () => refresh());
  test.addEventListener("change", () => refresh());
  const edited = () => refresh(500);
  field(form, "title").addEventListener("input", edited);
  field(form, "body").addEventListener("input", edited);
  required(form, "[data-vars]", HTMLElement).addEventListener("input", edited);

  // Removing a variable row does not trigger a native input event.
  const rows = required(form, "[data-var-rows]", HTMLElement);
  new MutationObserver(edited).observe(rows, { childList: true });
  return refresh;

  // Keep the previous preview visible while waiting for the latest edit.
  async function render(): Promise<void> {
    const url = section.dataset.templatePreview;
    if (!details?.open || !url) return;
    pending = new AbortController();
    const { signal } = pending;
    result.textContent = "Rendering…";
    try {
      const response = await fetch(url, {
        signal,
        method: "POST",
        redirect: "error",
        headers: {
          "Content-Type": "application/json",
          Accept: "application/json",
        },
        body: JSON.stringify({
          kind: form.dataset.kind,
          title: field(form, "title").value,
          body: field(form, "body").value,
          vars: variables(form),
          preset_metadata: JSON.parse(
            field(form, "preset_metadata").value || "null",
          ),
          test: test.checked,
          event: event.value,
        }),
      });
      const data = object(await response.json());
      if (signal.aborted) return;
      if (
        !response.ok ||
        typeof data?.title !== "string" ||
        typeof data.body !== "string"
      ) {
        output.hidden = true;
        result.textContent = text(data?.error) || "Unable to render preview.";
        return;
      }
      required(section, "[data-preview-title]", HTMLTextAreaElement).value =
        data.title;
      required(section, "[data-preview-body]", HTMLTextAreaElement).value =
        data.body;
      output.hidden = false;
      result.textContent = "";
    } catch (err) {
      if (signal.aborted) return;
      output.hidden = true;
      result.textContent =
        err instanceof Error && err.message === "Enter unique variable names."
          ? err.message
          : "Unable to render preview.";
    }
  }
}
