// The tables of the PC page: programs over the time shown, sensors, processes.

import { $, longName, spell } from "./base.js";
import { bytes, percent, programName, rate } from "./pc-parts.js";

const order = {}; // part -> [column, direction]

function cell(tag, content) {
  const el = document.createElement(tag);
  el.append(content);
  return el;
}

// table fills the one table of the page. rows: {cells, color, title}; a cell is
// [value, text]. Clicks on a head sort by it.
function table(part, heads, rows, first, again) {
  const [by, dir] = order[part] ?? first;
  const tr = document.createElement("tr");
  heads.forEach((label, i) => {
    const b = cell("button", label), th = cell("th", b);
    spell(b, b);
    if (i === by) th.setAttribute("aria-sort", dir < 0 ? "descending" : "ascending");
    b.onclick = () => { order[part] = [i, i === by ? -dir : i === 0 ? 1 : -1]; again(); };
    tr.append(th);
  });
  // A click must not land on a head that was swapped under the mouse.
  if ($("head").dataset.is !== `${part}${by}${dir}`) { $("head").replaceChildren(tr); $("head").dataset.is = `${part}${by}${dir}`; }
  rows.sort((a, b) => dir * (a.cells[by][0] < b.cells[by][0] ? -1 : a.cells[by][0] > b.cells[by][0] ? 1 : 0));
  $("rows").replaceChildren(...rows.map((r) => {
    const line = document.createElement("tr");
    r.cells.forEach(([, text], i) => {
      const td = cell("td", "");
      if (i === 0 && r.color) {
        const dot = document.createElement("span");
        dot.className = "dot";
        dot.style.setProperty("--tone", `var(${r.color})`);
        td.append(dot);
      }
      td.append(text);
      if (i === 0 && r.title) td.title = r.title;
      line.append(td);
    });
    return line;
  }));
}

export function programs(key, part, h, bands, again) {
  const color = new Map(bands.filter((b) => b.key).map((b) => [b.key, b.color]));
  const cols = part.cols.filter((c) => c.label !== "Load" && c.label !== "Memory" || Object.values(h.apps).some((a) => c.get(a, h) > 0));
  const rows = Object.entries(h.apps).filter(([, a]) => cols.some((c) => c.get(a, h) > 0)).map(([name, a]) => ({
    color: color.get(name), title: programName(name),
    cells: [[name.toLowerCase(), programName(name)], ...cols.map((c) => { const v = c.get(a, h); return [v, c.show(v)]; })],
  }));
  table(key, ["Program", ...cols.map((c) => c.label)], rows, [1, -1], again);
}

export function sensors(h, s, bands, again) {
  const color = new Map(bands.map((b) => [b.name, b.color]));
  const rows = Object.keys(h.s).filter((k) => k.startsWith("temp:")).map((k) => {
    const name = k.slice(5), { mean, peak } = h.s[k];
    const known = mean.filter((v) => v !== null), avg = known.reduce((a, b) => a + b, 0) / known.length;
    const top = peak.reduce((m, v) => Math.max(m, v ?? 0), 0);
    const show = (v) => `${Math.round(v)} °C`;
    return { color: color.get(name), cells: [[name, longName(name)], [s[k] ?? 0, s[k] ? show(s[k]) : ""], [avg, show(avg)], [top, show(top)]] };
  });
  table("heat", ["Sensor", "Now", "Mean", "Peak"], rows, [3, -1], again);
}

export function processes(list, find, again) {
  const words = find.toLowerCase().split(/\s+/).filter(Boolean);
  const rows = list.filter((p) => words.every((w) => `${p.pid} ${p.name} ${p.cmd} ${p.user}`.toLowerCase().includes(w))).map((p) => {
    const name = document.createDocumentFragment(), cmd = document.createElement("small");
    cmd.textContent = `  ${p.cmd}`;
    name.append(p.name, cmd);
    const disk = p.read + p.write, net = p.rx + p.tx, age = Date.now() / 1000 - p.start;
    return {
      title: p.cmd,
      cells: [[p.name.toLowerCase(), name], [p.pid, `${p.pid}`], [p.user, p.user], [p.cpu, p.cpu ? percent(p.cpu * 100) : ""], [p.mem, p.mem ? bytes(p.mem) : ""],
        [p.swap, p.swap ? bytes(p.swap) : ""], [disk, disk ? rate(disk) : ""], [net, net ? rate(net) : ""], [p.gpuOpen ? 1 + (p.gpu || 0) : 0, p.gpu >= 0.1 ? percent(p.gpu) : p.gpuOpen ? "open" : ""], [p.threads, `${p.threads}`], [age, span(age)]],
    };
  });
  table("procs", ["Process", "PID", "User", "CPU", "RAM", "Swap", "Disk", "Network", "GPU", "Threads", "Age"], rows, [3, -1], again);
}

function span(s) {
  if (s < 3600) return `${Math.max(0, Math.round(s / 60))} min`;
  return s < 2 * 86400 ? `${Math.round(s / 3600)} h` : `${Math.round(s / 86400)} days`;
}
