// What this file does: Provides a single-source createElementNS SVG icon factory shared across grab current app views.
// What happens if deleted: Studio tabs, tree nodes, and WCAG status badges cannot render SVG icons without violating zero-raw-SVG rules.

const SVG_NS = "http://www.w3.org/2000/svg";

const ICON_PATHS = Object.freeze({
  brand: "M12 2L3 7v10l9 5 9-5V7l-9-5zm0 2.2L18.5 7.8 12 11.4 5.5 7.8 12 4.2z",
  folder: "M3 6a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6z",
  file: "M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8l-6-6zm0 2l4 4h-4V4z",
  lock: "M7 11V7a5 5 0 0 1 10 0v4m-9 0h8a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2z",
  database: "M12 3c4.97 0 9 1.34 9 3v12c0 1.66-4.03 3-9 3s-9-1.34-9-3V6c0-1.66 4.03-3 9-3zm0 6c4.97 0 9-1.34 9-3m-18 6c0 1.66 4.03 3 9 3s9-1.34 9-3",
  palette: "M12 3a9 9 0 1 0 0 18h1.5a2 2 0 0 0 0-4H12a2 2 0 0 1 0-4h4a5 5 0 0 0 0-10h-4z",
  layout: "M3 4h18v16H3V4zm0 5h18M9 9v11",
  desktop: "M3 4h18v12H3V4zm6 16h6m-3-4v4",
  tablet: "M5 2h14v20H5V2zm7 17h.01",
  mobile: "M7 2h10v20H7V2zm5 17h.01",
  check: "M20 6L9 17l-5-5",
  warn: "M12 9v4m0 4h.01M10.3 3.9L1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z",
  undo: "M9 14L4 9l5-5m-5 5h11a5 5 0 1 1 0 10h-3",
  save: "M5 3h11l4 4v14H5V3zm3 0v6h7V3m-7 12h8",
});

/**
 * Create an accessible, currentColor SVG icon using document.createElementNS.
 * @param {string} name
 * @param {{ doc?: Document, className?: string, label?: string }} [options]
 * @returns {SVGSVGElement}
 */
export function createStudioIcon(name, options = {}) {
  const doc = options.doc || document;
  const svg = doc.createElementNS(SVG_NS, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "2");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  if (options.className) {
    svg.setAttribute("class", options.className);
  }
  if (options.label) {
    svg.setAttribute("role", "img");
    svg.setAttribute("aria-label", options.label);
  } else {
    svg.setAttribute("aria-hidden", "true");
  }
  const path = doc.createElementNS(SVG_NS, "path");
  path.setAttribute("d", ICON_PATHS[name] || ICON_PATHS.file);
  svg.appendChild(path);
  return svg;
}
