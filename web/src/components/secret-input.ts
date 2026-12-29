import { optional, target } from "../lib/dom";

import { secretCatalog, type Entry } from "./secret-catalog";
import { secretCreation } from "./secret-creation";
import { element, raw, references, secretRenderer } from "./secret-references";
import {
  placeCaret,
  selectionOffsets,
  type OffsetRange,
} from "./secret-selection";
import { pickerOptions, selectOption, positionPanel } from "./secret-picker";
// Bound the secret editor undo history.
const MAX_UNDO_SNAPSHOTS = 100;

// Initialize secret reference editors and autocomplete.
export function initSecretInputs(): void {
  // Enhance native receiver inputs without changing their submitted values or exposing credentials.
  const catalog = optional(document, "#secret-catalog", HTMLTemplateElement);
  const icon = optional(document, "#secret-key-icon", HTMLTemplateElement);
  if (!catalog || !icon) return;
  type Snapshot = { value: string; offset: number };
  type Mode = "picker" | "auto" | "details";
  const editors = new WeakMap<HTMLInputElement, SecretInput>();
  let sequence = 0;
  let active: SecretInput | null = null;
  const createDialog = optional(
    document,
    "#receiver-secret-create",
    HTMLDialogElement,
  );

  const secrets = secretCatalog(catalog, refreshEditors);
  const { chip, render, keyIcon } = secretRenderer(icon, secrets);
  const openCreation = secretCreation(createDialog, secrets);
  // Refresh safe picker metadata without replacing the receiver form or its selection.
  function refreshEditors() {
    for (const input of document.querySelectorAll<HTMLInputElement>(
      "input[data-secret-input]",
    )) {
      const editor = editors.get(input);
      if (!editor) continue;
      for (const node of editor.surface.querySelectorAll<HTMLElement>(
        "[data-reference]",
      )) {
        const ref = references(node.dataset.reference ?? "")[0];
        if (!ref) continue;
        const updated = chip(ref);
        node.title = updated.title;
        node.classList.toggle("secret-chip-unknown", !secrets.find(ref.name));
      }
    }
    if (active && active.mode !== "details") active.filter(active.search.value);
  }
  class SecretInput {
    readonly input: HTMLInputElement;
    readonly masked: boolean;
    readonly id: string;
    readonly shell: HTMLDivElement;
    readonly control: HTMLDivElement;
    readonly surface: HTMLDivElement;
    readonly trigger: HTMLButtonElement;
    readonly panel: HTMLDivElement;
    readonly search: HTMLInputElement;
    readonly list: HTMLDivElement;
    readonly empty: HTMLParagraphElement;
    readonly manage: HTMLAnchorElement;
    readonly details: HTMLDivElement;
    caret: OffsetRange;
    insertion: OffsetRange = [0, 0];
    mode: Mode = "picker";
    undo: Snapshot[] = [];
    redo: Snapshot[] = [];
    matches: Entry[] = [];
    options: HTMLDivElement[] = [];
    selected = -1;

    constructor(input: HTMLInputElement) {
      this.input = input;
      this.masked = input.type === "password";
      this.caret = [input.value.length, input.value.length];
      this.undo = [];
      this.redo = [];
      this.id = `secret-input-${++sequence}`;
      const label = input.closest("label");
      if (!label) throw new Error("Secret input requires a label");
      const name = (label.textContent ?? "").trim();
      input.id ||= `${this.id}-value`;
      label.htmlFor = input.id;
      this.shell = element("div", "secret-input");
      label.after(this.shell);
      this.control = element("div", "secret-input-control");
      this.shell.append(this.control);
      this.control.append(input);
      this.surface = element("div", "secret-input-surface");
      this.surface.id = `${this.id}-editor`;
      this.surface.spellcheck = false;
      this.surface.setAttribute("aria-label", name);
      this.surface.setAttribute("aria-controls", `${this.id}-list`);
      this.surface.setAttribute("aria-autocomplete", "list");
      this.surface.setAttribute("aria-expanded", "false");
      this.surface.setAttribute("role", "combobox");
      if (this.masked) {
        this.surface.classList.add("secret-password-preview");
        this.surface.setAttribute("role", "button");
        this.surface.removeAttribute("aria-autocomplete");
        this.surface.setAttribute("aria-label", `Edit ${name.toLowerCase()}`);
        this.surface.tabIndex = 0;
        this.surface.hidden = true;
        this.surface.addEventListener("click", () => this.focus());
        this.surface.addEventListener("keydown", (event) => {
          if (event.key === "Enter" || event.key === " ") {
            event.preventDefault();
            this.focus();
          }
        });
      } else {
        input.classList.add("secret-input-native");
        input.tabIndex = -1;
        input.setAttribute("aria-hidden", "true");
        label.id ||= `${this.id}-label`;
        this.surface.setAttribute("aria-labelledby", label.id);
        this.surface.contentEditable = "true";
        this.surface.tabIndex = 0;
        label.addEventListener("click", (event) => {
          event.preventDefault();
          this.focus();
        });
      }
      this.control.append(this.surface);
      this.trigger = element("button", "secret-input-trigger");
      this.trigger.type = "button";
      this.trigger.title = "Insert secret";
      this.trigger.setAttribute(
        "aria-label",
        `Insert secret into ${name.toLowerCase()}`,
      );
      this.trigger.setAttribute("aria-expanded", "false");
      this.trigger.setAttribute("aria-controls", `${this.id}-list`);
      this.trigger.append(keyIcon());
      this.control.append(this.trigger);
      this.panel = element("div", "secret-input-popover");
      this.panel.hidden = true;
      this.search = element("input", "secret-input-search");
      this.search.type = "search";
      this.search.placeholder = "Find a secret…";
      this.search.autocomplete = "off";
      this.search.setAttribute("aria-label", "Find a secret");
      this.search.setAttribute("role", "combobox");
      this.search.setAttribute("aria-autocomplete", "list");
      this.search.setAttribute("aria-controls", `${this.id}-list`);
      this.search.setAttribute("aria-expanded", "false");
      this.list = element("div", "secret-input-options");
      this.list.id = `${this.id}-list`;
      this.list.setAttribute("role", "listbox");
      this.list.setAttribute("aria-label", "Available secrets");
      this.empty = element("p", "muted secret-input-empty");
      this.manage = element("a", "secret-input-manage", "Manage secrets");
      this.manage.href = catalog?.dataset.manageUrl ?? "";
      this.manage.target = "_blank";
      this.manage.rel = "noopener noreferrer";
      this.manage.title = "Open Secrets in a new tab";
      const create = element(
        "button",
        "secret-input-create row-link",
        "Create secret",
      );
      create.type = "button";
      create.hidden = !createDialog;
      create.addEventListener("click", () => openCreation(this));
      this.details = element("div", "secret-input-details");
      this.details.hidden = true;
      this.panel.append(
        this.search,
        this.list,
        this.empty,
        this.details,
        create,
        this.manage,
      );
      this.shell.append(this.panel);
      this.bind();
      this.refresh();
    }

    range(): OffsetRange {
      if (this.masked)
        return [
          this.input.selectionStart ?? this.caret[0],
          this.input.selectionEnd ?? this.caret[1],
        ];
      return selectionOffsets(this.surface, this.caret);
    }

    focus(offset = this.caret[1]) {
      if (this.input.disabled) return;
      if (this.masked) {
        this.surface.hidden = true;
        this.input.classList.remove("secret-input-native");
        this.input.focus();
        this.input.setSelectionRange(offset, offset);
      } else {
        this.surface.focus();
        placeCaret(this.surface, offset);
      }
      this.caret = [offset, offset];
    }

    refresh() {
      if (!this.masked) render(this.surface, this.input.value);
      else {
        const preview =
          references(this.input.value).length > 0 &&
          document.activeElement !== this.input;
        this.surface.hidden = !preview;
        this.input.classList.toggle("secret-input-native", preview);
        this.input.tabIndex = preview ? -1 : 0;
        if (preview) render(this.surface, this.input.value, true);
        else this.surface.replaceChildren();
      }
      this.trigger.disabled = this.input.disabled;
      this.surface.setAttribute("aria-disabled", String(this.input.disabled));
      if (!this.masked)
        this.surface.contentEditable = String(!this.input.disabled);
      this.surface.tabIndex =
        this.input.disabled || (this.masked && this.surface.hidden) ? -1 : 0;
      this.surface.setAttribute("aria-required", String(this.input.required));
      this.surface.setAttribute(
        "aria-invalid",
        String(this.input.getAttribute("aria-invalid") === "true"),
      );
      this.trigger.classList.toggle(
        "has-reference",
        references(this.input.value).length > 0,
      );
      if (this.input.disabled) this.close();
    }

    update(value: string, offset: number, remember = true) {
      // Password editing uses the native input and its undo history.
      if (remember && !this.masked && value !== this.input.value) {
        this.undo.push({ value: this.input.value, offset: this.caret[1] });
        if (this.undo.length > MAX_UNDO_SNAPSHOTS) this.undo.shift();
        this.redo = [];
      }
      this.input.value = value;
      offset = Math.min(offset, this.input.value.length);
      this.caret = [offset, offset];
      this.input.removeAttribute("aria-invalid");
      this.refresh();
      this.focus(offset);
      this.input.dispatchEvent(new Event("input", { bubbles: true }));
    }

    replace(start: number, end: number, text: string) {
      const value =
        this.input.value.slice(0, start) + text + this.input.value.slice(end);
      if (this.input.maxLength >= 0 && value.length > this.input.maxLength)
        return;
      this.update(value, start + text.length);
    }

    // Match an unfinished reference immediately before the caret, not elsewhere in the field.
    autocomplete() {
      const [start, end] = this.range();
      if (start !== end) {
        this.close();
        return;
      }
      const match = this.input.value
        .slice(0, start)
        .match(/\$\{([a-z0-9_-]*)$/);
      if (!match) {
        this.close();
        return;
      }
      // Include the remainder of an existing reference so autocomplete replaces it instead of duplicating it.
      const suffix = this.input.value.slice(end).match(/^[a-z0-9_-]*\}/);
      this.open("auto", match[1] ?? "", [
        start - match[0].length,
        end + (suffix?.[0].length ?? 0),
      ]);
    }

    open(mode: Mode, query: string, range: OffsetRange) {
      if (this.input.disabled) return;
      if (active && active !== this) active.close();
      active = this;
      this.mode = mode;
      this.insertion = range;
      this.panel.hidden = false;
      this.details.hidden = true;
      this.list.hidden = false;
      this.search.setAttribute("aria-expanded", "true");
      this.search.hidden = mode !== "picker";
      this.trigger.setAttribute("aria-expanded", "true");
      this.surface.setAttribute("aria-expanded", "true");
      this.search.value = query;
      this.filter(query);
      if (mode === "picker") this.search.focus({ preventScroll: true });
      this.positionPanel();
    }

    filter(query: string) {
      const { matches, options } = pickerOptions(
        this,
        secrets.entries,
        query,
        keyIcon,
      );
      this.matches = matches;
      this.options = options;
      this.select(this.options.length ? 0 : -1);
      this.positionPanel();
    }

    positionPanel() {
      positionPanel(this.panel, this.shell, this.control);
    }
    // Inspect a chip's metadata without reading the actual credential.
    showDetails(node: Element) {
      const ref = references(this.input.value).find(
        (item) => item.start === this.chipStart(node),
      );
      if (!ref) return;
      this.open("details", "", [ref.start, ref.end]);
      this.search.hidden = true;
      this.list.hidden = true;
      this.empty.hidden = true;
      const entry = secrets.find(ref.name);
      const title = element("strong", "", ref.name || "Invalid reference");
      const description = element(
        "p",
        "muted",
        entry
          ? `${entry.source} · ${entry.used} receivers`
          : "Unknown secret. Replace or remove this reference.",
      );
      const remove = element(
        "button",
        "row-link danger-link",
        "Remove reference",
      );
      remove.type = "button";
      remove.addEventListener("click", () => {
        this.close();
        this.replace(ref.start, ref.end, "");
      });
      this.details.replaceChildren(title, description, remove);
      this.details.hidden = false;
      this.positionPanel();
    }

    chipStart(node: Node) {
      let offset = 0;
      for (const child of this.surface.childNodes) {
        if (child === node) return offset;
        offset += raw(child).length;
      }
      return -1;
    }

    select(index: number) {
      this.selected = index;
      const focused =
        this.mode === "picker"
          ? this.search
          : this.masked
            ? this.input
            : this.surface;

      selectOption(this.options, this.list, index, focused);
    }

    insert(name: string) {
      const [start, end] = this.insertion;
      this.close();
      this.replace(start, end, "${" + name + "}");
      if (this.masked && references(this.input.value).length) {
        this.input.blur();
        this.refresh();
        this.surface.focus({ preventScroll: true });
      }
    }

    close() {
      if (this.panel.hidden) return;
      this.panel.hidden = true;
      this.search.setAttribute("aria-expanded", "false");
      this.trigger.setAttribute("aria-expanded", "false");
      this.surface.setAttribute("aria-expanded", "false");
      for (const node of [this.search, this.input, this.surface])
        node.removeAttribute("aria-activedescendant");
      if (active === this) active = null;
    }

    navigate(event: KeyboardEvent) {
      if (this.panel.hidden) return false;
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        this.close();
        this.focus();
        return true;
      }
      if (this.mode === "details") return false;
      if (["ArrowDown", "ArrowUp"].includes(event.key) && this.options.length) {
        event.preventDefault();
        this.select(
          (this.selected +
            (event.key === "ArrowDown" ? 1 : -1) +
            this.options.length) %
            this.options.length,
        );
        return true;
      }
      if (
        ["Enter", "Tab"].includes(event.key) &&
        !event.shiftKey &&
        this.matches[this.selected]
      ) {
        event.preventDefault();
        this.insert(this.matches[this.selected]!.name);
        return true;
      }
      return false;
    }

    bind() {
      this.trigger.addEventListener("pointerdown", () => {
        this.caret = this.range();
      });
      this.trigger.addEventListener("click", () => {
        if (!this.panel.hidden && this.mode === "picker") {
          this.close();
          this.focus();
          return;
        }
        this.open("picker", "", this.caret);
      });
      this.trigger.addEventListener("keydown", (event) => this.navigate(event));
      this.search.addEventListener("input", () =>
        this.filter(this.search.value),
      );
      this.search.addEventListener("keydown", (event) => this.navigate(event));
      this.panel.addEventListener("keydown", (event) => {
        if (!event.defaultPrevented && event.key === "Escape")
          this.navigate(event);
      });
      this.input.addEventListener("secret-input-refresh", () => {
        this.close();
        this.refresh();
      });
      this.input.addEventListener("focus", () => {
        if (!this.masked || !this.surface.hidden) this.focus();
      });
      this.input.addEventListener("invalid", () => {
        this.surface.setAttribute("aria-invalid", "true");
        this.focus();
      });
      if (this.masked) {
        this.input.setAttribute("aria-controls", `${this.id}-list`);
        this.input.addEventListener("input", () => {
          this.caret = this.range();
          this.refresh();
          this.autocomplete();
        });
        this.input.addEventListener("keydown", (event) => this.navigate(event));
        this.input.addEventListener("blur", () => {
          this.caret = this.range();
          this.refresh();
        });
        this.input.addEventListener("select", () => {
          this.caret = this.range();
        });
        return;
      }
      this.surface.addEventListener("focus", () => {
        this.caret = this.range();
      });
      this.surface.addEventListener("pointerup", () => {
        this.caret = this.range();
      });
      this.surface.addEventListener("click", (event) => {
        const node = target(event)?.closest(".secret-chip");
        if (node) this.showDetails(node);
      });
      this.surface.addEventListener("keyup", () => {
        this.caret = this.range();
      });
      this.surface.addEventListener("blur", () => {
        this.caret = this.range();
      });
      this.surface.addEventListener("keydown", (event) => {
        if (this.navigate(event)) return;
        if (event.isComposing) return;
        const [start, end] = this.range();
        if (
          (event.ctrlKey || event.metaKey) &&
          ["z", "y"].includes(event.key.toLowerCase())
        ) {
          event.preventDefault();
          const redo = event.key.toLowerCase() === "y" || event.shiftKey;
          const from = redo ? this.redo : this.undo;
          const to = redo ? this.undo : this.redo;
          const item = from.pop();
          if (item) {
            to.push({ value: this.input.value, offset: end });
            this.update(item.value, item.offset, false); // replay without recording a new edit or clearing the redo stack
          }
          return;
        }
        if (event.key === "Enter") {
          event.preventDefault();
          return;
        }
        if (start === end && ["Backspace", "Delete"].includes(event.key)) {
          const ref = references(this.input.value).find((item) =>
            event.key === "Backspace"
              ? item.end === start
              : item.start === start,
          );
          if (ref) {
            event.preventDefault();
            this.replace(ref.start, ref.end, "");
            this.close();
          }
        }
      });
      this.surface.addEventListener("beforeinput", (event) => {
        if (!(event instanceof InputEvent)) return;
        if (["insertParagraph", "insertLineBreak"].includes(event.inputType)) {
          event.preventDefault();
          return;
        }
        // Avoid browser-generated non-breaking spaces and preserve the literal input exactly.
        if (
          event.inputType === "insertText" &&
          !event.isComposing &&
          event.data !== null
        ) {
          event.preventDefault();
          const [start, end] = this.range();
          this.replace(start, end, event.data.replace(/[\r\n]/g, ""));
          this.autocomplete();
        }
      });
      this.surface.addEventListener("input", (event) => {
        // Rebuilding chips mid-composition would interrupt IME input.
        if (event instanceof InputEvent && event.isComposing) return;
        const [, end] = this.range();
        this.update(raw(this.surface).replace(/[\r\n]/g, ""), end);
        this.autocomplete();
      });
      this.surface.addEventListener("compositionend", () => {
        const [, end] = this.range();
        this.update(raw(this.surface).replace(/[\r\n]/g, ""), end);
        this.autocomplete();
      });
      this.surface.addEventListener("paste", (event) => {
        event.preventDefault();
        const [start, end] = this.range();
        this.replace(
          start,
          end,
          (event.clipboardData?.getData("text/plain") ?? "").replace(
            /[\r\n]/g,
            "",
          ),
        );
        this.autocomplete();
      });
      for (const type of ["copy", "cut"] as const)
        this.surface.addEventListener(type, (event) => {
          const [start, end] = this.range();
          if (start === end) return;
          event.preventDefault();
          event.clipboardData?.setData(
            "text/plain",
            this.input.value.slice(start, end),
          );
          if (type === "cut") this.replace(start, end, "");
        });
      this.surface.addEventListener("drop", (event) => event.preventDefault());
    }
  }

  function enhance(root: ParentNode) {
    for (const input of root.querySelectorAll<HTMLInputElement>(
      "input[data-secret-input]",
    )) {
      if (!editors.has(input)) editors.set(input, new SecretInput(input));
    }
  }

  enhance(document);
  document.addEventListener("secret-input-added", (event) => {
    if (event.target instanceof Element) enhance(event.target);
  });
  document.addEventListener("pointerdown", (event) => {
    if (
      active &&
      event.target instanceof Node &&
      !active.shell.contains(event.target)
    )
      active.close();
  });
  document.addEventListener("focusin", (event) => {
    if (
      active &&
      event.target instanceof Node &&
      !active.shell.contains(event.target)
    )
      active.close();
  });
  window.addEventListener("resize", () => active?.positionPanel());
  document.addEventListener(
    "close",
    (event) => {
      if (
        active &&
        event.target instanceof Node &&
        event.target.contains(active.shell)
      )
        active.close();
    },
    true,
  );
}
