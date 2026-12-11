import { pairEditor } from "./pair-editor";
import { field, required } from "../lib/dom";
import { object } from "../lib/api";

// Describe a string-valued option displayed in a select control.
interface VariableOption {
  value: string;
  label: string;
}

// Describe one editable field from a preset's saved schema.
interface VariableDefinition {
  label: string;
  description: string;
  default: string;
  type: string;
  required: boolean;
  placeholder: string;
  order: number;
  options: VariableOption[];
}

// Preserve the editor schema independently of the installed preset catalog.
export interface PresetMetadata {
  name: string;
  description: string;
  vars: Record<string, VariableDefinition>;
}

// Read a string from server-rendered metadata without coercing arbitrary JSON.
function text(value: unknown): string {
  return typeof value === "string" ? value : "";
}

// Parse metadata without injecting HTML or accepting inherited object properties.
export function readPresetMetadata(value: unknown): PresetMetadata | undefined {
  const source = object(value);
  if (!source) return undefined;
  const vars: Record<string, VariableDefinition> = Object.create(
    null,
  ) as Record<string, VariableDefinition>;
  for (const [key, raw] of Object.entries(object(source.vars) ?? {})) {
    const definition = object(raw);
    if (!definition) continue;
    const options: VariableOption[] = [];
    for (const rawOption of Array.isArray(definition.options)
      ? definition.options
      : []) {
      const option = object(rawOption);
      if (option && typeof option.value === "string")
        options.push({ value: option.value, label: text(option.label) });
    }
    vars[key] = {
      label: text(definition.label),
      description: text(definition.description),
      default: text(definition.default),
      type: text(definition.type) || "text",
      required: definition.required === true,
      placeholder: text(definition.placeholder),
      order: typeof definition.order === "number" ? definition.order : 0,
      options,
    };
  }
  return {
    name: text(source.name),
    description: text(source.description),
    vars,
  };
}

// Collect native form controls for both predefined fields and custom rows.
export function variables(form: HTMLFormElement): Record<string, string> {
  const fields = new FormData(form);
  const names = fields.getAll("var_name");
  const values = fields.getAll("var_value");
  const result: Record<string, string> = Object.create(null) as Record<
    string,
    string
  >;
  if (names.length !== values.length)
    throw new Error("Enter unique variable names.");
  for (const [index, raw] of names.entries()) {
    const name = String(raw).trim();
    const value = String(values[index] ?? "");
    if (!name && !value) continue;
    if (!name || Object.hasOwn(result, name))
      throw new Error("Enter unique variable names.");
    result[name] = value;
  }
  return result;
}

// Initialize the predefined-field grid and separate custom-variable editor.
export function presetVariables(
  form: HTMLFormElement,
  fallback: PresetMetadata | undefined,
): { apply: (metadata: PresetMetadata) => void } {
  const grid = required(form, "[data-preset-fields]", HTMLElement);
  const empty = required(form, "[data-no-preset-fields]", HTMLElement);
  const custom = required(form, "[data-custom-variables]", HTMLDetailsElement);
  const customSummary = required(form, "[data-custom-summary]", HTMLElement);
  const summary = required(form, "[data-variable-summary]", HTMLElement);
  const snapshot = field(form, "preset_metadata");
  const saved = variables(form);
  let metadata: PresetMetadata | undefined;
  try {
    metadata = snapshot.value
      ? readPresetMetadata(JSON.parse(snapshot.value))
      : fallback;
  } catch {
    metadata = undefined;
  }

  const editor = pairEditor(form, {
    rows: "[data-var-rows]",
    template: "[data-var-template]",
    add: "[data-add-var]",
    remove: "[data-remove-var]",
    key: '[name="var_name"]',
    value: '[name="var_value"]',
    changed: updateSummary,
  });

  // Count the fields without exposing entered values in collapsed summaries.
  function updateSummary(): void {
    const predefined = grid.children.length;
    const extra = required(form, "[data-var-rows]", HTMLElement).children
      .length;
    customSummary.textContent = extra ? `${extra} configured` : "None";
    summary.textContent = predefined
      ? `${predefined} preset fields${extra ? ` · ${extra} custom` : ""}`
      : extra
        ? `${extra} custom`
        : "None";
    empty.hidden = predefined !== 0;
  }

  // Replace field layout while keeping all values not covered by the schema as custom rows.
  function render(values: Record<string, string>): void {
    grid.replaceChildren();
    editor.clear();
    const definitions = Object.entries(metadata?.vars ?? {}).sort(
      ([a, left], [b, right]) => {
        const leftOrder = left.order || Number.MAX_SAFE_INTEGER;
        const rightOrder = right.order || Number.MAX_SAFE_INTEGER;
        return leftOrder - rightOrder || a.localeCompare(b);
      },
    );
    for (const [key, definition] of definitions)
      grid.append(
        variableField(
          form.dataset.kind ?? "receiver",
          key,
          definition,
          values[key] ?? "",
        ),
      );
    for (const [key, value] of Object.entries(values)) {
      if (!metadata || !Object.hasOwn(metadata.vars, key))
        editor.append(key, value);
    }
    custom.open =
      required(form, "[data-var-rows]", HTMLElement).children.length > 0;
    snapshot.value = metadata ? JSON.stringify(metadata) : "";
    updateSummary();
    grid.dispatchEvent(new Event("secret-input-added", { bubbles: true }));
  }

  render(saved);
  return {
    apply: (next) => {
      metadata = next;
      const values: Record<string, string> = Object.create(null) as Record<
        string,
        string
      >;
      for (const [key, definition] of Object.entries(next.vars))
        values[key] = definition.default;
      render(values);
    },
  };
}

// Render a fixed-key field using native form controls and text-only metadata.
function variableField(
  kind: string,
  key: string,
  definition: VariableDefinition,
  value: string,
): HTMLElement {
  const wrapper = document.createElement("div");
  wrapper.className = "preset-variable";
  wrapper.dataset.variable = key;
  wrapper.dataset.variableType = definition.type;
  if (definition.description || definition.type === "textarea")
    wrapper.classList.add("preset-variable-wide");
  const name = document.createElement("input");
  name.type = "hidden";
  name.name = "var_name";
  name.value = key;
  const label = document.createElement("label");
  label.title = `.Vars.${key}`;
  const controlID = `preset-${kind}-${key}`;
  label.htmlFor = controlID;
  const caption = document.createElement("span");
  caption.textContent = definition.label || key;
  if (definition.required) {
    const marker = document.createElement("span");
    marker.className = "field-optional";
    marker.textContent = " *";
    marker.setAttribute("aria-hidden", "true");
    caption.append(marker);
  }
  const literal = document.createElement("div");
  wrapper.append(name, literal);
  literal.append(label);
  label.append(caption);
  const reference = value.includes("${");
  const textOnly = definition.type === "text";
  const literalValue = reference && !textOnly ? "" : value;
  if (definition.type === "boolean") {
    const control = document.createElement("input");
    control.type = "checkbox";
    control.checked = literalValue === "true";
    control.id = controlID;
    const stored = document.createElement("input");
    stored.type = "hidden";
    stored.name = "var_value";
    stored.value = literalValue || "false";
    control.addEventListener("change", () => {
      stored.value = String(control.checked);
    });
    label.prepend(control);
    literal.append(stored);
  } else if (definition.type === "color") {
    label.append(colorField(definition, literalValue, controlID));
  } else {
    const control = stringField(definition, literalValue);
    control.id = controlID;
    if (textOnly && control instanceof HTMLInputElement)
      control.setAttribute("data-secret-input", "");
    label.append(control);
  }
  if (!textOnly)
    addReferenceMode(wrapper, literal, definition, value, reference);
  if (definition.description) {
    const help = document.createElement("small");
    help.className = "muted";
    help.textContent = definition.description;
    help.id = `${controlID}-help`;
    for (const control of label.querySelectorAll("input, select, textarea"))
      control.setAttribute("aria-describedby", help.id);
    wrapper.append(help);
  }
  return wrapper;
}

// Switch typed controls to an ordinary secret-reference input without submitting both values.
function addReferenceMode(
  wrapper: HTMLElement,
  literal: HTMLElement,
  definition: VariableDefinition,
  value: string,
  reference: boolean,
): void {
  const section = document.createElement("div");
  const label = document.createElement("label");
  label.textContent = `${definition.label || "Variable"} (secret reference)`;
  const input = document.createElement("input");
  input.type = "text";
  input.autocomplete = "off";
  input.spellcheck = false;
  input.placeholder = "${secret-name}";
  input.required = definition.required;
  input.value = reference ? value : "";
  input.setAttribute("data-secret-input", "");
  label.append(input);
  section.append(label);

  const toggle = document.createElement("button");
  toggle.type = "button";
  toggle.className = "secondary-action";
  wrapper.append(section, toggle);
  const controls = literal.querySelectorAll<
    HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement
  >("input, select, textarea");
  const stored = required(literal, '[name="var_value"]', HTMLElement);

  // Only the active control participates in native validation and form submission.
  function update(): void {
    literal.hidden = reference;
    section.hidden = !reference;
    for (const control of controls) control.disabled = reference;
    input.disabled = !reference;
    if (reference) {
      stored.removeAttribute("name");
      input.name = "var_value";
    } else {
      input.removeAttribute("name");
      stored.setAttribute("name", "var_value");
    }
    toggle.textContent = reference
      ? "Use literal value"
      : "Use secret reference";
    input.dispatchEvent(new Event("secret-input-refresh"));
  }
  toggle.addEventListener("click", () => {
    reference = !reference;
    update();
    wrapper.dispatchEvent(new Event("input", { bubbles: true }));
  });
  update();
}

// Create a named string control for text, multiline, number and enumerated values.
function stringField(
  definition: VariableDefinition,
  value: string,
): HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement {
  let control: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;
  switch (definition.type) {
    case "select": {
      control = document.createElement("select");
      control.add(new Option("Choose…", ""));
      for (const option of definition.options)
        control.add(new Option(option.label || option.value, option.value));
      // Preserve a previously saved out-of-schema value until the user replaces it.
      if (value && !definition.options.some((option) => option.value === value))
        control.add(new Option(`${value} (not in preset)`, value));
      break;
    }
    case "textarea":
      control = document.createElement("textarea");
      control.rows = 3;
      control.placeholder = definition.placeholder;
      break;
    default:
      control = document.createElement("input");
      control.type = definition.type === "number" ? "number" : "text";
      if (control.type === "number") control.step = "any";
      control.placeholder = definition.placeholder;
      break;
  }
  control.name = "var_value";
  control.value = value;
  // Native numeric inputs discard invalid legacy values; preserve them for explicit correction.
  if (
    control instanceof HTMLInputElement &&
    control.type === "number" &&
    value &&
    control.value === ""
  ) {
    control.type = "text";
    control.inputMode = "decimal";
    control.value = value;
  }
  control.required = definition.required;
  control.autocomplete = "off";
  return control;
}

// Pair a native color picker with a named, editable hex value; only the text is submitted.
function colorField(
  definition: VariableDefinition,
  value: string,
  controlID: string,
): HTMLElement {
  const wrapper = document.createElement("span");
  wrapper.className = "preset-color-control";
  const picker = document.createElement("input");
  picker.type = "color";
  picker.setAttribute("aria-label", `${definition.label || "Color"} picker`);
  const input = document.createElement("input");
  input.type = "text";
  input.name = "var_value";
  input.id = controlID;
  input.value = value;
  input.pattern = "#[0-9a-fA-F]{6}";
  input.placeholder = definition.placeholder || "#RRGGBB";
  input.required = definition.required;
  input.spellcheck = false;
  input.autocomplete = "off";
  // Synchronize the swatch only for valid RGB colors; preserve empty optional values.
  function sync(): void {
    picker.value = /^#[0-9a-fA-F]{6}$/.test(input.value)
      ? input.value
      : "#000000";
  }
  input.addEventListener("input", sync);
  picker.addEventListener("input", () => {
    input.value = picker.value;
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  sync();
  wrapper.append(picker, input);
  return wrapper;
}
