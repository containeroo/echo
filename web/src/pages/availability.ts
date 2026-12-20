// Align with the inspected bar and keep the tooltip inside the viewport.
function position(bar: HTMLElement, tip: HTMLElement): void {
  const rect = bar.getBoundingClientRect();
  const center = rect.left + (rect.width - tip.offsetWidth) / 2;
  const above = rect.top - tip.offsetHeight - 10;
  tip.style.left =
    Math.max(8, Math.min(center, innerWidth - tip.offsetWidth - 8)) + "px";
  tip.style.top = (above >= 8 ? above : rect.bottom + 10) + "px";
}

// Only counts fetched for this exact snapshot are cached, on the tooltip itself.
async function loadCounts(
  bar: HTMLAnchorElement,
  tip: HTMLElement,
): Promise<void> {
  if (tip.dataset.loaded) return;
  tip.dataset.loaded = "pending";
  const url = new URL(bar.href);
  url.searchParams.set("summary", "activity");
  let counts: Record<string, unknown> = {};
  try {
    const response = await fetch(url, { redirect: "error" });
    if (!response.ok) throw new Error("Activity unavailable");
    const data = await response.json();
    if (!data || typeof data !== "object")
      throw new Error("Invalid activity counts");
    counts = data;
    tip.dataset.loaded = "true";
  } catch {
    delete tip.dataset.loaded;
  }

  for (const field of tip.querySelectorAll<HTMLElement>("[data-count]")) {
    const value = counts[field.dataset.count ?? ""];
    field.textContent =
      typeof value === "number" ? value.toLocaleString() : "Unavailable";
    field.classList.toggle(
      "incident",
      field.dataset.count !== "pings" && typeof value === "number" && value > 0,
    );
  }
  if (!tip.hidden) position(bar, tip);
}

// Delegate events because live refresh replaces all thirty rolling intervals.
export function initAvailability(): void {
  let active: HTMLAnchorElement | undefined;
  let timer: number | undefined;

  function hide(): void {
    clearTimeout(timer);
    const tip = active?.nextElementSibling;
    if (tip instanceof HTMLElement) tip.hidden = true;
    active = undefined;
  }

  function show(event: Event): void {
    const bar = event.target;
    if (
      !(bar instanceof HTMLAnchorElement) ||
      !bar.hasAttribute("data-availability-day")
    )
      return;
    const tip = bar.nextElementSibling;
    if (!(tip instanceof HTMLElement) || active === bar) return;
    hide();
    active = bar;
    tip.hidden = false;
    position(bar, tip);
    timer = window.setTimeout(() => void loadCounts(bar, tip), 180);
  }

  function leave(event: Event): void {
    if (event.target === active) hide();
  }

  document.addEventListener("mouseover", show);
  document.addEventListener("mouseout", leave);
  document.addEventListener("focusin", show);
  document.addEventListener("focusout", leave);
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape") hide();
  });
  window.addEventListener("resize", hide);
  window.addEventListener("scroll", hide, true);
}
