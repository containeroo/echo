import { object } from "../lib/api";
import { markPristine } from "./unsaved";
import { optional, target } from "../lib/dom";

// Limit the number of visible masking dots.
const MAX_MASKED_CHARACTERS = 12;
// Bound the secret editor undo history.
const MAX_UNDO_SNAPSHOTS = 100;
// Reserve space between the control and its popover.
const POPOVER_GAP_PX = 8;

// Initialize secret reference editors and autocomplete.
export function initSecretInputs(): void {
  // Enhance native receiver inputs without changing their submitted values or exposing credentials.
  const catalog = optional(document, "#secret-catalog", HTMLTemplateElement);
  const icon = optional(document, "#secret-key-icon", HTMLTemplateElement);
  if (!catalog || !icon) return;
  let entries = Array.from(
    catalog.content.querySelectorAll<HTMLElement>("[data-secret-name]"),
    (item) => ({
      name: item.dataset.secretName ?? "",
      source: sourceLabel(item.dataset.secretSource ?? ""),
      used: item.dataset.secretUsed ?? "0",
    }),
  );
  let byName = new Map(entries.map((entry) => [entry.name, entry]));
  type Entry = (typeof entries)[number];
  type OffsetRange = [number, number];
  type Snapshot = { value: string; offset: number };
  type Reference = { start: number; end: number; text: string; name: string };
  type Mode = "picker" | "auto" | "details";
  const editors = new WeakMap<HTMLInputElement, SecretInput>();
  let sequence = 0;
  let active: SecretInput | null = null;
  const createDialog = optional(
    document,
    "#receiver-secret-create",
    HTMLDialogElement,
  );
  const createForm = createDialog?.querySelector<HTMLFormElement>(
    "[data-inline-secret]",
  );
  let creatingFor: SecretInput | undefined;
  let catalogRequest: AbortController | undefined;

  // Refresh safe picker metadata without replacing the receiver form or its selection.
  function updateCatalog(next: Entry[]): void {
    entries = next;
    byName = new Map(entries.map((entry) => [entry.name, entry]));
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
        node.classList.toggle("secret-chip-unknown", !byName.has(ref.name));
      }
    }
    if (active && active.mode !== "details") active.filter(active.search.value);
  }

  // Read metadata from the same authorized scope as the receiver.
  async function refreshCatalog(): Promise<void> {
    if (
      !catalog?.dataset.manageUrl ||
      !document.querySelector("#receiver-editor[open]")
    )
      return;
    catalogRequest?.abort();
    const request = new AbortController();
    catalogRequest = request;
    try {
      const response = await fetch(catalog.dataset.manageUrl, {
        headers: { Accept: "application/json" },
        cache: "no-store",
        redirect: "error",
        signal: request.signal,
      });
      if (!response.ok) return;
      const result: unknown = await response.json();
      if (catalogRequest !== request || !Array.isArray(result)) return;
      const next: Entry[] = [];
      for (const value of result) {
        const item = object(value);
        if (
          typeof item?.name !== "string" ||
          typeof item.used_by !== "number" ||
          typeof item.source !== "string"
        )
          return;
        next.push({
          name: item.name,
          source: sourceLabel(item.source),
          used: String(item.used_by),
        });
      }
      updateCatalog(next);
    } catch {
      // Keep the current catalog on temporary failures; the next focus retries.
    }
  }

  function sourceLabel(source: string): string {
    return (
      (
        {
          encrypted: "Encrypted value",
          env: "Environment variable",
          file: "Mounted file",
        } as Record<string, string>
      )[source] ?? "Unknown source"
    );
  }

  // Preserve the original insertion range while the nested creation dialog is open.
  function openCreation(editor: SecretInput): void {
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
        catalogRequest?.abort();
        catalogRequest = undefined;
        updateCatalog(
          [
            ...entries.filter((entry) => entry.name !== name),
            { name, source: sourceLabel(source), used: "0" },
          ].sort((a, b) => a.name.localeCompare(b.name)),
        );
        const editor = creatingFor;
        creatingFor = undefined;
        form.reset();
        markPristine(form);
        dialog.close();
        editor.insert(name);
        void refreshCatalog();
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
    window.addEventListener("focus", () => void refreshCatalog());
    document.addEventListener("visibilitychange", () => {
      if (!document.hidden) void refreshCatalog();
    });
  }

  function element<K extends keyof HTMLElementTagNameMap>(
    tag: K,
    className: string,
    text?: string,
  ): HTMLElementTagNameMap[K] {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined) node.textContent = text;
    return node;
  }

  function keyIcon() {
    return icon?.content.cloneNode(true) ?? document.createDocumentFragment();
  }

  // Only the raw reference contributes to the submitted value, never chip labels or controls.
  function raw(node: Node): string {
    if (node instanceof Text) return node.data;
    if (node instanceof HTMLElement && node.dataset.reference !== undefined)
      return node.dataset.reference;
    return Array.from(node.childNodes, raw).join("");
  }

  function references(value: string): Reference[] {
    return Array.from(value.matchAll(/\$\{([^{}]*)\}/g), (match) => ({
      start: match.index,
      end: match.index + match[0].length,
      text: match[0],
      name: match[1] ?? "",
    }));
  }

  function chip(ref: Reference) {
    const entry = byName.get(ref.name);
    const node = element(
      "span",
      `secret-chip${entry ? "" : " secret-chip-unknown"}`,
    );
    node.dataset.reference = ref.text;
    node.contentEditable = "false";
    node.title = entry
      ? `${entry.name} · ${entry.source} · ${entry.used} receivers`
      : `Unknown secret: ${ref.name}`;
    node.append(
      keyIcon(),
      element("span", "secret-chip-name", ref.name || "Invalid reference"),
    );
    return node;
  }

  // Render text and atomic chips; literal password text is never rendered in the preview.
  function render(node: HTMLElement, value: string, masked = false) {
    const fragment = document.createDocumentFragment();
    let offset = 0;
    const literal = (text: string) =>
      document.createTextNode(
        masked && text
          ? "•".repeat(Math.min(text.length, MAX_MASKED_CHARACTERS))
          : text,
      );
    for (const ref of references(value)) {
      fragment.append(literal(value.slice(offset, ref.start)), chip(ref));
      offset = ref.end;
    }
    fragment.append(literal(value.slice(offset)));
    node.replaceChildren(fragment);
  }

  function selectionOffsets(
    surface: HTMLElement,
    fallback: OffsetRange,
  ): OffsetRange {
    const selection = window.getSelection();
    if (
      !selection?.rangeCount ||
      !surface.contains(selection.anchorNode) ||
      !surface.contains(selection.focusNode)
    )
      return fallback;
    const range = selection.getRangeAt(0);
    const offset = (node: Node, index: number) => {
      const prefix = document.createRange();
      prefix.selectNodeContents(surface);
      prefix.setEnd(node, index);
      return raw(prefix.cloneContents()).length; // count the reference syntax, not the visible chip text
    };
    return [
      offset(range.startContainer, range.startOffset),
      offset(range.endContainer, range.endOffset),
    ];
  }

  function placeCaret(surface: HTMLElement, offset: number) {
    const range = document.createRange();
    for (const node of surface.childNodes) {
      const length = raw(node).length;
      if (offset <= length) {
        if (node.nodeType === Node.TEXT_NODE) range.setStart(node, offset);
        else if (offset === 0)
          range.setStartBefore(node); // chips are atomic: the caret cannot enter their contents
        else range.setStartAfter(node);
        range.collapse(true);
        const selection = window.getSelection();
        selection?.removeAllRanges();
        selection?.addRange(range);
        return;
      }
      offset -= length;
    }
    range.selectNodeContents(surface);
    range.collapse(false);
    window.getSelection()?.removeAllRanges();
    window.getSelection()?.addRange(range);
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
      this.matches = entries.filter((entry) =>
        entry.name.includes(query.toLowerCase()),
      );
      this.list.replaceChildren();
      this.options = this.matches.map((entry, index) => {
        const option = element("div", "secret-input-option");
        option.id = `${this.id}-option-${index}`;
        option.setAttribute("role", "option");
        option.append(
          keyIcon(),
          element("span", "secret-option-name", entry.name),
          element("small", "muted", entry.source),
        );
        option.addEventListener("pointerdown", (event) =>
          event.preventDefault(),
        );
        option.addEventListener("click", () => this.insert(entry.name));
        this.list.append(option);
        return option;
      });
      this.empty.hidden = this.options.length > 0;
      this.empty.textContent = entries.length
        ? "No matching secrets."
        : "No secrets yet. Create one to reuse it here.";
      this.select(this.options.length ? 0 : -1);
      this.positionPanel();
    }

    // Keep the popover inside the modal viewport, flipping above the input when needed.
    positionPanel() {
      if (this.panel.hidden) return;
      this.panel.classList.remove("is-above");
      const modal = this.shell.closest("dialog")?.getBoundingClientRect();
      const control = this.control.getBoundingClientRect();
      const bottom = Math.min(
        window.innerHeight,
        modal?.bottom ?? window.innerHeight,
      );
      const top = Math.max(0, modal?.top ?? 0);
      if (
        bottom - control.bottom < this.panel.offsetHeight + POPOVER_GAP_PX &&
        control.top - top > bottom - control.bottom
      ) {
        this.panel.classList.add("is-above");
      }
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
      const entry = byName.get(ref.name);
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
      for (const [i, option] of this.options.entries())
        option.setAttribute("aria-selected", String(i === index));
      const target = this.options[index];
      const focused =
        this.mode === "picker"
          ? this.search
          : this.masked
            ? this.input
            : this.surface;
      if (target) {
        focused.setAttribute("aria-activedescendant", target.id);
        // Keep keyboard selection in the list viewport without scrolling the dialog.
        const top = target.offsetTop - this.list.offsetTop;
        if (top < this.list.scrollTop) this.list.scrollTop = top;
        else if (
          top + target.offsetHeight >
          this.list.scrollTop + this.list.clientHeight
        )
          this.list.scrollTop =
            top + target.offsetHeight - this.list.clientHeight;
      } else focused.removeAttribute("aria-activedescendant");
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
