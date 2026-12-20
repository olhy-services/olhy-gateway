// Generates the mascot SVGs in site/assets from site/guara-sprite.js, so the
// page, the favicon and the icons always show the same lobo-guará.
// Usage: node site/tools/pixel-assets.mjs
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import vm from "node:vm";

const site = join(dirname(fileURLToPath(import.meta.url)), "..");
const sandbox = {};
vm.runInNewContext(readFileSync(join(site, "guara-sprite.js"), "utf8"), { globalThis: sandbox });
const { colors, sit, point } = sandbox.OLHY_GUARA;

const BG = "#0B0B0C";
const CYAN = "#7CE7FF";

function rects(rows, ox = 0, oy = 0, x0 = 0, x1 = Infinity, y0 = 0, y1 = Infinity) {
  const out = [];
  rows.forEach((row, y) => {
    if (y < y0 || y > y1) return;
    // Merge horizontal runs of the same colour to keep the SVG small.
    let x = Math.max(0, x0);
    const end = Math.min(row.length - 1, x1);
    while (x <= end) {
      const ch = row[x];
      const color = colors[ch];
      if (!color) { x += 1; continue; }
      let run = 1;
      while (x + run <= end && row[x + run] === ch) run += 1;
      out.push(`<rect x="${x - x0 + ox}" y="${y - y0 + oy}" width="${run}" height="1" fill="${color}"/>`);
      x += run;
    }
  });
  return out.join("");
}

function svg(viewW, viewH, w, h, title, body) {
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${viewW} ${viewH}" width="${w}" height="${h}" shape-rendering="crispEdges" role="img"><title>${title}</title>${body}</svg>\n`;
}

// Icon / favicon: the head with its big ears, on the page background, with a
// cyan portal step under it.
const head = rects(sit, 2, 3, 13, 33, 0, 16);
const icon = svg(24, 24, 512, 512, "Olhy Gateway",
  `<rect width="24" height="24" fill="${BG}"/>${head}<rect x="2" y="21" width="20" height="1" fill="${CYAN}"/>`);
writeFileSync(join(site, "assets/icon.svg"), icon);
writeFileSync(join(site, "assets/favicon.svg"), icon.replace('width="512" height="512"', 'width="32" height="32"'));

// Pointing wolf used next to the install commands.
writeFileSync(join(site, "assets/guara-point.svg"),
  svg(34, 38, 272, 304, "Lobo-guará apontando o caminho", rects(point)));

console.log("assets/icon.svg, assets/favicon.svg, assets/guara-point.svg");
