// Keep only the current plot observed as live refresh replaces chart elements.
let markerObserver: ResizeObserver | undefined;
let observedSVG: SVGSVGElement | undefined;

// A measurement keeps its original time position and current projected position.
interface DurationPoint {
  element: SVGGElement;
  timeX: number;
  x: number;
  y: number;
}

// Enhance the server-rendered time chart after initial load and each live refresh.
export function initDurationChart(root: ParentNode, spacing = "run"): void {
  const chart = root.querySelector<HTMLElement>("[data-duration-chart]");
  if (!observedSVG?.isConnected) {
    markerObserver?.disconnect();
    observedSVG = undefined;
  }
  if (!chart) return;

  const plot = chart.querySelector<HTMLElement>("[data-duration-plot]")!;
  const svg = plot.querySelector("svg")!;
  const line = svg.querySelector("polyline")!;
  const baseline = svg.querySelector<SVGPathElement>(
    "[data-duration-baseline]",
  );
  const points = Array.from(
    svg.querySelectorAll<SVGGElement>("[data-duration-point]"),
    (element): DurationPoint => ({
      element,
      timeX: Number(element.dataset.x),
      x: Number(element.dataset.x),
      y: Number(element.dataset.y),
    }),
  );
  if (!points.length) return;
  observeMarkerScale(svg);
  const labels = plot.querySelectorAll(".execution-chart-labels span");
  const select = chart.querySelector("select")!;
  const reading = chart.querySelector<HTMLElement>("[data-duration-reading]")!;
  const axis = svg.querySelector<SVGPathElement>(".execution-axis")!.getBBox();
  const last = points.length - 1;
  let selected = last;

  // Keep a single keyboard stop even when many completions share a timestamp.
  function inspect(index: number): void {
    points[selected]?.element.classList.remove("is-selected");
    selected = Math.max(0, Math.min(last, index));
    const point = points[selected]!;
    point.element.classList.add("is-selected");
    const description = point.element.querySelector("title")!.textContent;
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
      point.x = byRun ? axis.x + fraction * axis.width : point.timeX;
      point.element.setAttribute(
        "transform",
        `translate(${point.x} ${point.y})`,
      );
      return `${point.x},${point.y}`;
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
      const center = new DOMPoint(point.x, point.y).matrixTransform(matrix);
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
function baselinePath(points: DurationPoint[]): string {
  let previous = false;
  const parts: string[] = [];
  for (const point of points) {
    const y = point.element.dataset.baselineY;
    if (y === undefined) {
      previous = false;
      continue;
    }
    const x = point.x;
    parts.push(previous ? `L${x},${y}` : `M${x},${y} h0.01`);
    previous = true;
  }
  return parts.join(" ");
}

// Undo the SVG's independent axis scaling so markers retain their screen-pixel shapes.
function observeMarkerScale(svg: SVGSVGElement): void {
  markerObserver?.disconnect();
  observedSVG = svg;

  function update(): void {
    const matrix = svg.getScreenCTM();
    if (!matrix || !matrix.a || !matrix.d) return;

    svg.style.setProperty(
      "--duration-marker-x",
      String(1 / Math.abs(matrix.a)),
    );
    svg.style.setProperty(
      "--duration-marker-y",
      String(1 / Math.abs(matrix.d)),
    );
  }

  update();
  markerObserver = new ResizeObserver(update);
  markerObserver.observe(svg);
}
