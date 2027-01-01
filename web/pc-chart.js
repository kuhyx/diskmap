// Charts of the PC page: pure canvas drawing, no state.

const css = (name) => getComputedStyle(document.documentElement).getPropertyValue(name).trim();
export const COLORS = ["--cat-1", "--cat-2", "--cat-3", "--cat-4", "--cat-5", "--cat-6"];
export const OTHER = "--text-muted";

// PAD is the room for the numbers around a plot.
export const PAD = { left: 76, right: 8, top: 8, bottom: 24 };

function open(canvas) {
  const dpr = window.devicePixelRatio || 1;
  const { width, height } = canvas.getBoundingClientRect();
  canvas.width = Math.round(width * dpr);
  canvas.height = Math.round(height * dpr);
  const ctx = canvas.getContext("2d");
  ctx.scale(dpr, dpr);
  return { ctx, width, height };
}

// ticks gives round steps of 1, 2 or 5 (or the same of 1024 for bytes).
function ticks(max, unit) {
  const base = unit === "bytes" ? 1024 ** Math.floor(Math.log(Math.max(1, max)) / Math.log(1024)) : 1;
  const raw = max / base / 4, ten = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 5, 10].map((m) => m * ten).find((s) => s >= raw) * base;
  const out = [];
  for (let v = 0; v <= max * 1.0001; v += step) out.push(v);
  return out;
}

const STEPS = [60, 120, 300, 600, 900, 1800, 3600, 7200, 10800, 21600, 43200, 86400, 2 * 86400, 7 * 86400, 14 * 86400];

function timeTicks(from, to, width) {
  const want = (to - from) / Math.max(2, width / 110);
  const zone = new Date(from * 1000).getTimezoneOffset() * 60;
  const out = [];
  if (want > 14 * 86400) { // whole months
    const d = new Date(from * 1000);
    for (let m = new Date(d.getFullYear(), d.getMonth() + 1, 1); m / 1000 < to; m = new Date(m.getFullYear(), m.getMonth() + 1, 1)) {
      out.push([m / 1000, m.toLocaleDateString([], { month: "short", year: "numeric" })]);
    }
    return out;
  }
  const step = STEPS.find((s) => s >= want);
  for (let t = Math.ceil((from - zone) / step) * step + zone; t < to; t += step) {
    const d = new Date(t * 1000);
    const midnight = d.getHours() === 0 && d.getMinutes() === 0;
    out.push([t, step >= 86400 || midnight ? d.toLocaleDateString([], { day: "numeric", month: "short" })
      : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })]);
  }
  return out;
}

const xOf = (h, width) => (t) => PAD.left + ((t - h.from) / (h.to - h.from)) * (width - PAD.left - PAD.right);

// timeAt is the other way round: the time under a pixel.
export function timeAt(h, width, px) {
  const part = (px - PAD.left) / (width - PAD.left - PAD.right);
  return h.from + Math.min(1, Math.max(0, part)) * (h.to - h.from);
}

function grid(ctx, h, width, height, max, unit, format) {
  const x = xOf(h, width), y = (v) => height - PAD.bottom - (v / max) * (height - PAD.top - PAD.bottom);
  ctx.font = `12px ${css("--font-sans")}`;
  ctx.fillStyle = css("--text-muted");
  ctx.strokeStyle = css("--border");
  ctx.lineWidth = 1;
  ctx.textBaseline = "middle";
  ctx.textAlign = "right";
  for (const v of ticks(max, unit)) {
    const at = Math.round(y(v)) + 0.5;
    ctx.beginPath(); ctx.moveTo(PAD.left, at); ctx.lineTo(width - PAD.right, at); ctx.stroke();
    ctx.fillText(format(v), PAD.left - 8, Math.max(8, at));
  }
  times(ctx, h, width, height, x);
  return { x, y };
}

// times writes the clock under a plot, without labels that would touch.
function times(ctx, h, width, height, x) {
  ctx.textAlign = "center";
  let free = PAD.left;
  for (const [t, label] of timeTicks(h.from, h.to, width)) {
    const half = ctx.measureText(label).width / 2;
    if (x(t) - half < free || x(t) + half > width) continue;
    ctx.fillText(label, x(t), height - 10);
    free = x(t) + half + 12;
  }
}

// runs cuts a line at its holes, so time without data stays empty.
function runs(h, v) {
  const out = [];
  let run = null;
  v.forEach((value, i) => {
    if (value === null) { run = null; return; }
    if (!run) out.push(run = []);
    run.push([h.t[i], value, i]);
  });
  return out;
}

const biggest = (list) => list.reduce((m, v) => (v > m ? v : m), 0);

// drawStack paints bands on each other and the peak as a line above them.
// bands: [{color, v}], the first one at the bottom. top: the least height.
export function drawStack(canvas, h, bands, { peak, unit, format, top = 0 }) {
  const { ctx, width, height } = open(canvas);
  const sums = h.t.map((_, i) => bands.reduce((s, b) => s + (b.v[i] ?? 0), 0));
  const max = Math.max(top, biggest(sums), peak ? biggest(peak) : 0) || 1;
  const { x, y } = grid(ctx, h, width, height, max, unit, format);
  const low = h.t.map(() => 0);
  const w = x(h.from + h.step) - x(h.from);
  for (const b of bands) {
    ctx.fillStyle = css(b.color);
    ctx.beginPath();
    b.v.forEach((v, i) => {
      if (!v) return;
      const left = Math.max(PAD.left, x(h.t[i]));
      ctx.rect(left, y(low[i] + v), Math.min(width - PAD.right, x(h.t[i]) + w + 0.5) - left, y(low[i]) - y(low[i] + v));
      low[i] += v;
    });
    ctx.fill();
  }
  if (peak) line(ctx, h, peak, x, y, css("--text"), 1);
}

function line(ctx, h, v, x, y, color, size) {
  ctx.strokeStyle = color;
  ctx.lineWidth = size;
  ctx.lineJoin = "round";
  for (const run of runs(h, v)) {
    ctx.beginPath();
    for (const [t, value] of run) ctx.lineTo(x(Math.min(h.to, t + h.step / 2)), y(value));
    if (run.length === 1) ctx.lineTo(x(Math.min(h.to, run[0][0] + h.step / 2)) + 2, y(run[0][1]));
    ctx.stroke();
  }
}

// drawLines paints one line for each of lines: [{color, v}].
export function drawLines(canvas, h, lines, { unit, format, top = 0 }) {
  const { ctx, width, height } = open(canvas);
  const max = Math.max(top, ...lines.map((l) => biggest(l.v))) * 1.05 || 1;
  const { x, y } = grid(ctx, h, width, height, max, unit, format);
  for (const l of lines) line(ctx, h, l.v, x, y, css(l.color), 2);
}

// drawCores paints a strip for each core: the fuller the core, the stronger.
export function drawCores(canvas, h) {
  const { ctx, width, height } = open(canvas);
  const n = h.cores.length;
  if (!n) return;
  const room = height - PAD.top - PAD.bottom, each = room / n, x = xOf(h, width);
  const w = x(h.from + h.step) - x(h.from);
  ctx.font = `12px ${css("--font-sans")}`;
  ctx.textBaseline = "middle";
  ctx.textAlign = "right";
  h.cores.forEach((v, c) => {
    const y = PAD.top + c * each;
    ctx.globalAlpha = 1;
    ctx.fillStyle = css("--surface-2");
    ctx.fillRect(PAD.left, y, width - PAD.left - PAD.right, each - 1);
    ctx.fillStyle = css("--accent");
    v.forEach((load, i) => {
      if (!load) return;
      ctx.globalAlpha = Math.min(1, load / 100);
      const left = Math.max(PAD.left, x(h.t[i]));
      ctx.fillRect(left, y, Math.min(width - PAD.right, x(h.t[i]) + w + 0.5) - left, each - 1);
    });
    ctx.globalAlpha = 1;
    ctx.fillStyle = css("--text-muted");
    if (c % Math.ceil(14 / each) === 0) ctx.fillText(`Core ${c + 1}`, PAD.left - 8, y + each / 2);
  });
  times(ctx, h, width, height, x);
}

// drawSpark paints the small line in the list of parts.
export function drawSpark(canvas, h, v, top, on) {
  const { ctx, width, height } = open(canvas);
  const max = Math.max(top, biggest(v)) || 1;
  const x = (t) => ((t - h.from) / (h.to - h.from)) * width, y = (n) => height - 2 - (n / max) * (height - 4);
  line(ctx, h, v, x, y, css(on ? "--on-fill" : "--accent"), 1.5);
}
