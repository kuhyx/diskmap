// Treemap layout and colors: pure functions, no DOM.

const PALETTE = ["#C57293", "#398FC0", "#C85A32", "#228736", "#8D58BB", "#686D2C"];

// squarify lays out sizes (desc) in rect, returning [x,y,w,h] per item.
export function squarify(sizes, x, y, w, h) {
  const out = [];
  const total = sizes.reduce((a, b) => a + b, 0);
  if (total <= 0 || w <= 0 || h <= 0) return sizes.map(() => [x, y, 0, 0]);
  const scale = (w * h) / total;
  const areas = sizes.map((s) => s * scale);
  let i = 0;
  while (i < areas.length) {
    const side = Math.min(w, h);
    const worst = (sum, lo, hi) => Math.max((side * side * hi) / (sum * sum), (sum * sum) / (side * side * lo));
    let sum = areas[i], lo = sum, hi = sum, j = i + 1;
    for (; j < areas.length; j++) {
      const a = areas[j], lo2 = Math.min(lo, a), hi2 = Math.max(hi, a);
      if (worst(sum + a, lo2, hi2) > worst(sum, lo, hi)) break;
      sum += a; lo = lo2; hi = hi2;
    }
    const thick = sum / side;
    let off = 0;
    for (; i < j; i++) {
      const len = areas[i] / thick;
      out.push(w >= h ? [x, y + off, thick, len] : [x + off, y, len, thick]);
      off += len;
    }
    if (w >= h) { x += thick; w -= thick; } else { y += thick; h -= thick; }
  }
  return out;
}

export function colorFor(name) {
  const dot = name.lastIndexOf(".");
  const ext = dot > 0 ? name.slice(dot + 1) : name;
  let h = 0;
  for (const c of ext) h = (h * 31 + c.charCodeAt(0)) | 0;
  return PALETTE[Math.abs(h) % PALETTE.length];
}

// A chain of folders in which each holds over 95% of the one above is one item:
// target is the folder at its end, chainName is "Media / 2026".
export const target = (k) => (k.end ? { ...k.end, dir: true } : k);
export const chainName = (k) => (k.end
  ? [k.name, ...k.end.path.slice(k.path.length).split("/").filter(Boolean)].join(" / ") : k.name);

// layout adds the boxes of node's children to rects, parents first. A box is
// {x, y, w, h, node, parent, depth}: node is null for the items too small to
// draw, head marks a folder with a name line, bare one inside a chain, whose
// first folder already names it.
export function layout(node, x, y, w, h, depth, rects, chainEnd = null) {
  const items = (node.kids || []).filter((k) => k.size > 0).map((k) => ({ node: k, size: k.size }));
  if (node.more && node.moreSize > 0) items.push({ node: null, size: node.moreSize });
  const boxes = squarify(items.map((i) => i.size), x, y, w, h);
  items.forEach(({ node: k }, i) => {
    const [bx, by, bw, bh] = boxes[i];
    if (bw < 1 || bh < 1) return;
    const bare = !!k && !!chainEnd && (k.path === chainEnd || chainEnd.startsWith(`${k.path}/`));
    const r = { x: bx, y: by, w: bw, h: bh, node: k, parent: node, depth, bare };
    rects.push(r);
    if (!k?.dir || !k.kids) return;
    if (bare) { layout(k, bx, by, bw, bh, depth, rects, chainEnd); return; }
    r.head = bw > 60 && bh > 48;
    const pad = r.head ? 3 : 1, top = r.head ? 20 : 1;
    layout(k, bx + pad, by + top, bw - 2 * pad, bh - top - pad, depth + 1, rects, k.end?.path);
  });
}
