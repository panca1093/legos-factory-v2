// Enhances rendered markdown in place: mermaid, Graphviz and SVG code blocks become drawings, table columns can be dragged wider.

let seq = 0;
let loader: Promise<typeof import("mermaid").default> | undefined;

function cssVar(name: string) {
  return getComputedStyle(document.documentElement)
    .getPropertyValue(name)
    .trim();
}

async function mermaid() {
  loader ??= import("mermaid").then((m) => m.default);
  const mm = await loader;
  mm.initialize({
    startOnLoad: false,
    securityLevel: "strict",
    // HTML labels are measured with the page's CSS and come out the wrong size; SVG text keeps the layout right.
    htmlLabels: false,
    flowchart: { htmlLabels: false },
    theme: "base",
    fontFamily: cssVar("--font-sans"),
    themeVariables: {
      darkMode: document.documentElement.dataset.theme === "dark",
      background: cssVar("--surface"),
      primaryColor: cssVar("--tint"),
      primaryTextColor: cssVar("--ink"),
      primaryBorderColor: cssVar("--line-strong"),
      secondaryColor: cssVar("--info-soft"),
      tertiaryColor: cssVar("--warning-soft"),
      lineColor: cssVar("--muted"),
      textColor: cssVar("--ink"),
      noteBkgColor: cssVar("--warning-soft"),
      noteTextColor: cssVar("--ink"),
    },
  });
  return mm;
}

// Mermaid sizes its viewBox while the page's CSS is still settling, which can crop the drawing; refit to what was drawn.
function fitViewBox(svg: SVGSVGElement | null) {
  if (!svg?.getBBox) return;
  const b = svg.getBBox();
  if (!b.width || !b.height) return;
  svg.setAttribute(
    "viewBox",
    `${b.x - 8} ${b.y - 8} ${b.width + 16} ${b.height + 16}`,
  );
  svg.style.maxWidth = `${b.width + 16}px`;
}

let gvLoader: Promise<{ dot: (src: string) => string }> | undefined;
const graphviz = () =>
  (gvLoader ??= import("@hpcc-js/wasm-graphviz").then((m) =>
    m.Graphviz.load(),
  ));

// SVG from an agent is untrusted: keep shapes and text, drop scripts, event handlers and foreign content.
async function cleanSvg(src: string) {
  const { default: purify } = await import("dompurify");
  const out = purify.sanitize(src, {
    USE_PROFILES: { svg: true, svgFilters: true },
  });
  if (!out.trim().startsWith("<svg")) throw new Error("not an <svg> document");
  return out;
}

const drawers: Record<
  string,
  (src: string, view: HTMLElement) => Promise<string>
> = {
  mermaid: async (src, view) =>
    (await (await mermaid()).render(`md-mermaid-${++seq}`, src, view)).svg,
  dot: async (src) => cleanSvg((await graphviz()).dot(src)),
  svg: cleanSvg,
};
drawers.graphviz = drawers.dot;

function button(label: string, onClick: () => void) {
  const b = document.createElement("button");
  b.type = "button";
  b.textContent = label;
  b.addEventListener("click", onClick);
  return b;
}

async function renderDiagram(pre: HTMLElement, lang: string) {
  const src = pre.textContent ?? "";
  const box = document.createElement("div");
  box.className = "md-diagram";
  const bar = document.createElement("div");
  bar.className = "md-diagram-bar";
  const view = document.createElement("div");
  view.className = "md-diagram-view";
  view.dataset.kind = lang === "graphviz" ? "dot" : lang;
  pre.replaceWith(box);
  box.append(bar, view, pre);
  pre.hidden = true;
  try {
    view.innerHTML = await drawers[lang](src, view);
    if (lang === "mermaid") fitViewBox(view.querySelector("svg"));
  } catch (e) {
    view.remove();
    pre.hidden = false;
    const err = document.createElement("p");
    err.className = "md-diagram-err";
    err.textContent = `Diagram could not be drawn: ${e instanceof Error ? e.message.split("\n")[0] : String(e)}`;
    box.append(err);
    return;
  }
  const showCode = button("Code", () => {
    const code = pre.hidden;
    pre.hidden = !code;
    view.hidden = code;
    showCode.textContent = code ? "Diagram" : "Code";
  });
  const copy = button("Copy", () => void navigator.clipboard?.writeText(src));
  bar.append(showCode, copy);
}

// Dragged columns keep a fixed width; the last column takes what is left, so the table never leaves a gap.
function resizableColumns(table: HTMLTableElement) {
  const heads = [...table.querySelectorAll<HTMLTableCellElement>("thead th")];
  const sized = heads.slice(0, -1);
  const fit = () =>
    (table.style.minWidth = `${sized.reduce((n, h) => n + parseFloat(h.style.width), 0) + 120}px`);
  sized.forEach((th) => {
    const grip = document.createElement("span");
    grip.className = "md-col-grip";
    grip.title = "Drag to resize, double-click to reset";
    grip.addEventListener("pointerdown", (e) => {
      e.preventDefault();
      if (table.style.tableLayout !== "fixed") {
        sized.forEach((h) => (h.style.width = `${h.offsetWidth}px`));
        table.style.tableLayout = "fixed";
        fit();
      }
      const start = e.clientX,
        from = parseFloat(th.style.width);
      const move = (ev: PointerEvent) => {
        th.style.width = `${Math.max(48, from + ev.clientX - start)}px`;
        fit();
      };
      const up = () => {
        window.removeEventListener("pointermove", move);
        window.removeEventListener("pointerup", up);
      };
      window.addEventListener("pointermove", move);
      window.addEventListener("pointerup", up);
    });
    grip.addEventListener("dblclick", () => {
      sized.forEach((h) => (h.style.width = ""));
      table.style.tableLayout = table.style.minWidth = "";
    });
    th.append(grip);
  });
}

export function enhance(root: HTMLElement | undefined) {
  if (!root) return;
  root.querySelectorAll<HTMLElement>("pre[data-lang]").forEach((pre) => {
    const lang = pre.dataset.lang!.toLowerCase();
    if (drawers[lang] && !pre.closest(".md-diagram"))
      void renderDiagram(pre, lang);
  });
  root
    .querySelectorAll<HTMLTableElement>("table:not([data-enhanced])")
    .forEach((t) => {
      t.dataset.enhanced = "1";
      resizableColumns(t);
    });
}
