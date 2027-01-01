// The parts of the PC: what each shows in the list, the charts and the table.

import { fmtBytes } from "./base.js";
import { COLORS, OTHER } from "./pc-chart.js";

// The fields of a program, in the order of App in pc/row.go.
export const F = { cpu: 0, cpuPeak: 1, mem: 2, memPeak: 3, swap: 4, read: 5, write: 6, rx: 7, tx: 8, gpu: 9, vram: 10, gpuOpen: 11, procs: 12 };

export const bytes = (v) => fmtBytes(Math.round(v));
export const rate = (v) => `${fmtBytes(Math.round(v))}/s`;
export const percent = (v) => `${v < 10 ? v.toFixed(1) : Math.round(v)} %`;
export const cores = (v) => `${v < 10 ? v.toFixed(2) : v.toFixed(1)} cores`;
const plain = (v) => `${Number(v.toPrecision(3))}`;
const degrees = (v) => `${Math.round(v)} °C`;
const turns = (v) => `${Math.round(v)} rpm`;
export function hours(s) {
  if (s < 60) return `${Math.round(s)} s`;
  if (s < 3600) return `${Math.round(s / 60)} min`;
  return `${(s / 3600).toFixed(s < 36000 ? 1 : 0)} h`;
}

export function programName(name) {
  if (name === "*") return "Others";
  if (name === "?") return "Unknown";
  return name;
}

const mean = (h, key) => h.s[key]?.mean ?? h.t.map(() => null);
const plus = (a, b) => a.map((v, i) => (v === null && b[i] === null ? null : (v ?? 0) + (b[i] ?? 0)));
const has = (h, key) => !!h.s[key];

// stacked makes the bands of a chart: the biggest programs, and the rest of
// what the whole PC used in grey.
function stacked(h, rank, total, names) {
  const top = (h.top[rank] ?? []).filter((a) => a.name !== "?");
  const bands = top.map((a, i) => ({ name: programName(a.name), key: a.name, color: COLORS[i], v: a.v }));
  const rest = total.map((v, i) => (v === null ? null : Math.max(0, v - bands.reduce((s, b) => s + (b.v[i] ?? 0), 0))));
  return [...bands, { name: names, color: OTHER, v: rest }];
}

// A line that is zero all along (a fan that is not there) is left out.
const lines = (h, list) => list.filter(([key]) => mean(h, key).some((v) => v))
  .map(([key, name], i) => ({ name, color: COLORS[i] ?? OTHER, v: mean(h, key) }));
const named = (h, kind) => Object.keys(h.s).filter((k) => k.startsWith(`${kind}:`)).sort()
  .map((k) => [k, k.slice(kind.length + 1).replace(/^Fan 2$/, "CPU fan")]);

const column = (label, get, show) => ({ label, get, show });
const seconds = (h) => h.seconds;

// Each part: now(s) is the text in the list, line the key of its small line,
// chart and detail give what to draw, facts the numbers, cols the table.
export const PARTS = {
  cpu: {
    name: "CPU",
    now: (s, f) => [percent(s.cpu), s["temp:CPU"] ? degrees(s["temp:CPU"]) : `${f.cores} cores`],
    spark: (h) => [mean(h, "cpu"), 100],
    chart: (h, f) => ({
      bands: stacked(h, "cpu", mean(h, "cpu").map((v) => (v === null ? null : (v / 100) * f.cores)), "Others"),
      peak: h.s.cpu?.peak.map((v) => (v === null ? null : (v / 100) * f.cores)), unit: "", axis: (v) => `${plain(v)} cores`, format: cores,
    }),
    detail: () => ({ cores: true }),
    facts: (s) => [["Heat", s["temp:CPU"], degrees], ["Power", s["cpu.watt"], (v) => `${Math.round(v)} W`], ["Speed", s["cpu.mhz"], (v) => `${(v / 1000).toFixed(2)} GHz`],
      ["Programs", s["cpu.user"], percent], ["Kernel", s["cpu.system"], percent], ["Waiting", s["cpu.iowait"], percent], ["Queue", s["cpu.queue"], plain]],
    sort: 0,
    cols: [column("Cores", (a) => a[F.cpu], (v) => v.toFixed(2)), column("Peak", (a) => a[F.cpuPeak], (v) => v.toFixed(2)),
      column("Time", (a, h) => a[F.cpu] * seconds(h), hours)],
    note: () => "",
  },
  mem: {
    name: "RAM",
    now: (s) => [bytes(s["mem.used"]), `of ${bytes(s["mem.size"])}`],
    spark: (h, s) => [mean(h, "mem.used"), s["mem.size"]],
    chart: (h, f, s) => ({ bands: stacked(h, "mem", mean(h, "mem.used"), "Others"), peak: h.s["mem.used"]?.peak, top: s["mem.size"], unit: "bytes", axis: bytes, format: bytes }),
    detail: (h) => ({ lines: lines(h, [["swap.used", "Swap"], ["mem.cache", "Cache"], ["mem.free", "Free"], ["mem.shared", "Shared"], ["mem.kernel", "Kernel"]]), unit: "bytes", axis: bytes, format: bytes }),
    facts: (s) => [["Free", s["mem.free"], bytes], ["Cache", s["mem.cache"], bytes], ["Swap", s["swap.used"], bytes], ["Shared", s["mem.shared"], bytes],
      ["Kernel", s["mem.kernel"], bytes], ["Stalled", s["stall.mem"], percent]],
    sort: 0,
    cols: [column("RAM", (a) => a[F.mem], bytes), column("Peak", (a) => a[F.memPeak], bytes), column("Swap", (a) => a[F.swap], bytes)],
    note: () => "",
  },
  gpu: {
    name: "GPU",
    now: (s) => [s.gpu === undefined ? bytes(s["gpu.mem"] ?? 0) : percent(s.gpu), s["temp:GPU"] ? degrees(s["temp:GPU"]) : ""],
    spark: (h, s) => (has(h, "gpu") ? [mean(h, "gpu"), 100] : [mean(h, "gpu.mem"), s["gpu.size"]]),
    chart: (h, f, s) => (has(h, "gpu")
      ? { bands: stacked(h, "gpu", mean(h, "gpu"), "Others"), peak: h.s.gpu.peak, top: 100, unit: "", axis: percent, format: percent }
      : { bands: [{ name: "Memory", color: COLORS[0], v: mean(h, "gpu.mem") }], peak: h.s["gpu.mem"]?.peak, unit: "bytes", axis: bytes, format: bytes, top: (s["gpu.size"] ?? 0) / 8 }),
    detail: (h) => ({ lines: lines(h, named(h, "temp").filter(([, n]) => n.startsWith("GPU"))), unit: "", axis: degrees, format: degrees }),
    facts: (s) => [["Load", s.gpu, percent], ["Memory", s["gpu.mem"], bytes], ["Size", s["gpu.size"], bytes], ["Heat", s["temp:GPU"], degrees], ["Hotspot", s["temp:GPU hot spot"], degrees],
      ["Power", s["gpu.watt"], (v) => `${Math.round(v)} W`], ["Fan", s["fan:GPU fan"], turns]],
    sort: 0,
    cols: [column("Load", (a) => a[F.gpu], percent), column("Memory", (a) => a[F.vram], bytes), column("Open", (a) => a[F.gpuOpen], (v) => percent(Math.min(100, v * 100)))],
    // The driver is named, as nouveau tells the load only with the diskmap-gpu service.
    note: (f) => (f.gpu ? `${f.gpu} · ${f.driver}` : ""),
  },
  net: {
    name: "Network",
    now: (s) => [`↓ ${rate(s["net.rx"] ?? 0)} ↑ ${rate(s["net.tx"] ?? 0)}`],
    spark: (h) => [plus(mean(h, "net.rx"), mean(h, "net.tx")), 1024],
    chart: (h) => ({ bands: stacked(h, "net", plus(mean(h, "net.rx"), mean(h, "net.tx")), "Others"), unit: "bytes", axis: rate, format: rate }),
    detail: (h) => ({ lines: lines(h, [["net.rx", "Down"], ["net.tx", "Up"]]), unit: "bytes", axis: rate, format: rate }),
    facts: (s) => [["Down", s["net.rx"], rate], ["Up", s["net.tx"], rate], ["Connections", s["net.open"], plain], ["Resent", s["net.resent"], (v) => `${plain(v)}/s`], ["Lost", s["net.lost"], (v) => `${plain(v)}/s`]],
    sort: 0,
    cols: [column("Down", (a, h) => a[F.rx] * seconds(h), bytes), column("Up", (a, h) => a[F.tx] * seconds(h), bytes), column("Speed", (a) => a[F.rx] + a[F.tx], rate)],
    note: () => "",
  },
  disk: {
    name: "Disk",
    now: (s) => [`${rate((s["disk.read"] ?? 0) + (s["disk.write"] ?? 0))}`, `${percent(s["disk.busy"] ?? 0)} busy`],
    spark: (h) => [plus(mean(h, "disk.read"), mean(h, "disk.write")), 1024],
    chart: (h) => ({ bands: stacked(h, "disk", plus(mean(h, "disk.read"), mean(h, "disk.write")), "Others"), unit: "bytes", axis: rate, format: rate }),
    detail: (h) => ({ lines: lines(h, [["disk.read", "Read"], ["disk.write", "Written"]]), unit: "bytes", axis: rate, format: rate }),
    facts: (s) => [["Read", s["disk.read"], rate], ["Written", s["disk.write"], rate], ["Busy", s["disk.busy"], percent], ["Wait", s["disk.wait"], (v) => `${plain(v)} ms`], ["Stalled", s["stall.disk"], percent],
      ["Full", s["space.used"] / s["space.size"] * 100, percent]],
    sort: 0,
    cols: [column("Read", (a, h) => a[F.read] * seconds(h), bytes), column("Written", (a, h) => a[F.write] * seconds(h), bytes), column("Speed", (a) => a[F.read] + a[F.write], rate)],
    note: () => "",
  },
  heat: {
    name: "Heat",
    now: (s) => [s["temp:CPU"] ? `CPU ${degrees(s["temp:CPU"])}` : "", s["temp:GPU"] ? `GPU ${degrees(s["temp:GPU"])}` : ""],
    spark: (h) => [mean(h, "temp:CPU"), 100],
    chart: (h) => ({ lines: lines(h, [["temp:CPU", "CPU"], ["temp:GPU", "GPU"], ["temp:GPU hot spot", "GPU hot spot"], ["temp:SSD", "SSD"], ["temp:RAM", "RAM"], ["temp:Board", "Board"]]), unit: "", axis: degrees, format: degrees }),
    detail: (h) => ({ lines: lines(h, named(h, "fan")), unit: "", axis: turns, format: turns }),
    facts: (s) => Object.keys(s).filter((k) => k.startsWith("fan:")).sort().map((k) => [k.slice(4).replace(/^Fan 2$/, "CPU fan"), s[k], turns]).concat([["Power", s["cpu.watt"], (v) => `${Math.round(v)} W`]]),
    sensors: true,
    note: () => "",
  },
  procs: { name: "Processes", now: (s, f, n) => [`${n ?? ""}`, `${plain(s["procs.started"] ?? 0)} new/s`], spark: () => null },
};
