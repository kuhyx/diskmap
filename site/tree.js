// In-browser stand-in for the Go scan tree: pure functions, no DOM.
// A node is {name, size, count, kids?}; only a folder has kids.

const join = (dir, name) => (dir === "/" ? `/${name}` : `${dir}/${name}`);
const order = (a, b) => b.size - a.size || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0);

// buildTree turns [["a/b.txt", bytes], ...] into a folder named root.
export function buildTree(root, files) {
  const top = { name: root, kids: new Map() };
  for (const [rel, size] of files) {
    const parts = rel.split("/").filter(Boolean);
    let dir = top;
    for (const p of parts.slice(0, -1)) {
      if (!dir.kids.get(p)?.kids) dir.kids.set(p, { name: p, kids: new Map() });
      dir = dir.kids.get(p);
    }
    const name = parts.at(-1);
    if (name) dir.kids.set(name, { name, size, count: 1 });
  }
  return total(top);
}

function total(n) {
  if (!n.kids) return n;
  const kids = [...n.kids.values()].map(total).sort(order);
  return sum({ name: n.name, kids });
}

function sum(n) {
  n.size = n.kids.reduce((a, k) => a + k.size, 0);
  n.count = n.kids.reduce((a, k) => a + k.count, 1); // itself included, as in scan.go
  return n;
}

// chain lists the nodes from root down to path, or null.
function chain(root, path) {
  if (path === root.name) return [root];
  if (!path.startsWith(`${root.name}/`)) return null;
  const out = [root];
  for (const p of path.slice(root.name.length + 1).split("/")) {
    const next = out.at(-1).kids?.find((k) => k.name === p);
    if (!next) return null;
    out.push(next);
  }
  return out;
}

// view answers /api/tree: the node at path with depth levels below it.
export function view(root, path, depth, limit) {
  const node = chain(root, path)?.at(-1);
  return node ? entry(node, path, depth, limit) : null;
}

function entry(n, path, depth, limit) {
  const e = { name: n.name, path, size: n.size, count: n.count, dir: !!n.kids };
  if (!n.kids || depth === 0) return e;
  const rest = n.kids.slice(limit);
  if (rest.length) {
    e.more = rest.length;
    e.moreSize = rest.reduce((a, k) => a + k.size, 0);
  }
  e.kids = n.kids.slice(0, limit).map((k) => entry(k, join(path, k.name), depth - 1, limit));
  return e;
}

// remove answers /api/delete for one path, with the guards of server.go.
export function remove(root, path) {
  if (path === root.name) return { path, ok: false, error: "refusing to delete a scan root" };
  const nodes = chain(root, path);
  if (!nodes) return { path, ok: false, error: "not in the scanned tree" };
  const gone = nodes.pop();
  nodes.at(-1).kids = nodes.at(-1).kids.filter((k) => k !== gone);
  for (const n of nodes.reverse()) sum(n).kids.sort(order);
  return { path, ok: true };
}

// fileCount is the number of files below n, folders not counted.
export const fileCount = (n) => (n.kids ? n.kids.reduce((a, k) => a + fileCount(k), 0) : 1);
