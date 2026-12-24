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
    let row = [areas[i]];
    let j = i + 1;
    const worst = (r) => {
      const s = r.reduce((a, b) => a + b, 0);
      const mx = Math.max(...r), mn = Math.min(...r);
      return Math.max((side * side * mx) / (s * s), (s * s) / (side * side * mn));
    };
    while (j < areas.length && worst([...row, areas[j]]) <= worst(row)) row.push(areas[j++]);
    const sum = row.reduce((a, b) => a + b, 0);
    const thick = sum / side;
    let off = 0;
    for (const a of row) {
      const len = a / thick;
      out.push(w >= h ? [x, y + off, thick, len] : [x + off, y, len, thick]);
      off += len;
    }
    if (w >= h) { x += thick; w -= thick; } else { y += thick; h -= thick; }
    i = j;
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

export function layout(node, x, y, w, h, depth, rects) {
  const kids = (node.kids || []).filter((k) => k.size > 0);
  const items = kids.map((k) => ({ node: k, size: k.size }));
  if (node.more && node.moreSize > 0) items.push({ node: null, size: node.moreSize });
  const boxes = squarify(items.map((i) => i.size), x, y, w, h);
  items.forEach((it, i) => {
    const [bx, by, bw, bh] = boxes[i];
    if (bw < 1 || bh < 1) return;
    const r = { x: bx, y: by, w: bw, h: bh, node: it.node, depth };
    rects.push(r);
    const k = it.node;
    if (k && k.dir && k.kids && bw > 40 && bh > 40) {
      layout(k, bx + 3, by + 20, bw - 6, bh - 23, depth + 1, rects);
    }
  });
}
