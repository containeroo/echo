// Enhance the server-rendered time chart after initial load and each live refresh.
export function initDurationChart(root: ParentNode, spacing = "run"): void {
  const chart = root.querySelector<HTMLElement>("[data-duration-chart]");
  if (!chart) return;

  const plot = chart.querySelector<HTMLElement>("[data-duration-plot]")!;
  const svg = plot.querySelector("svg")!;
  const line = svg.querySelector("polyline")!;
  const baseline = svg.querySelector<SVGPathElement>(
    "[data-duration-baseline]",
  );
  const points = Array.from(svg.querySelectorAll("circle"));
  const labels = plot.querySelectorAll(".execution-chart-labels span");
  const select = chart.querySelector("select")!;
  const reading = chart.querySelector<HTMLElement>("[data-duration-reading]")!;
  const axis = svg.querySelector<SVGPathElement>(".execution-axis")!.getBBox();
  const times = points.map((point) => point.cx.baseVal.value);
  const last = points.length - 1;
  let selected = last;

  // Keep a single keyboard stop even when many completions share a timestamp.
  function inspect(index: number): void {
    points[selected]?.classList.remove("is-selected");
    selected = Math.max(0, Math.min(last, index));
    const point = points[selected]!;
    point.classList.add("is-selected");
    const description = point.querySelector("title")!.textContent;
    const text = `Run ${selected + 1} of ${points.length} · ${description}`;
    reading.textContent = text;
    plot.setAttribute("aria-valuenow", String(selected + 1));
    plot.setAttribute("aria-valuetext", text);
  }

  // Project the same measurements by completion order or by elapsed time.
  function layout(): void {
    const byRun = select.value === "run";
    const coords = points.map((point, index) => {
      const fraction = last ? index / last : 0.5;
      const x = byRun ? axis.x + fraction * axis.width : times[index]!;
      point.cx.baseVal.value = x;
      return `${x},${point.cy.baseVal.value}`;
    });
    line.setAttribute("points", coords.join(" "));
    if (baseline) baseline.setAttribute("d", baselinePath(points));
    labels[0]!.textContent = byRun ? "Oldest shown" : timeStart;
    labels[1]!.textContent = byRun ? "Latest" : "Now";
  }

  // Compare distances in screen pixels because the axes scale independently.
  function inspectNearest(event: PointerEvent): void {
    const matrix = svg.getScreenCTM();
    if (!matrix) return;

    let nearest = last;
    let distance = Infinity;
    points.forEach((point, index) => {
      const center = new DOMPoint(
        point.cx.baseVal.value,
        point.cy.baseVal.value,
      ).matrixTransform(matrix);
      const dx = center.x - event.clientX;
      const dy = center.y - event.clientY;
      const score = dx * dx + dy * dy;
      if (score <= distance) {
        nearest = index;
        distance = score;
      }
    });
    if (nearest !== selected) inspect(nearest);
  }

  const timeStart = labels[0]!.textContent;
  select.value = last === 0 ? "time" : spacing;
  select.hidden = last === 0;
  select.addEventListener("change", layout);
  layout();
  reading.hidden = false;
  plot.tabIndex = 0;
  plot.setAttribute("role", "slider");
  plot.setAttribute("aria-label", "Inspect execution duration");
  plot.setAttribute("aria-valuemin", "1");
  plot.setAttribute("aria-valuemax", String(points.length));
  inspect(last);

  svg.addEventListener("pointermove", inspectNearest);
  svg.addEventListener("pointerdown", inspectNearest);
  plot.addEventListener("keydown", (event) => {
    switch (event.key) {
      case "Home":
        inspect(0);
        break;
      case "End":
        inspect(last);
        break;
      case "ArrowLeft":
      case "ArrowDown":
        inspect(selected - 1);
        break;
      case "ArrowRight":
      case "ArrowUp":
        inspect(selected + 1);
        break;
      default:
        return;
    }
    event.preventDefault();
  });
}

// Keep historical comparison baselines aligned with their execution points in both spacing modes.
function baselinePath(points: SVGCircleElement[]): string {
  let previous = false;
  const parts: string[] = [];
  for (const point of points) {
    const y = point.dataset.baselineY;
    if (y === undefined) {
      previous = false;
      continue;
    }
    const x = point.cx.baseVal.value;
    parts.push(previous ? `L${x},${y}` : `M${x},${y} h0.01`);
    previous = true;
  }
  return parts.join(" ");
}
