// Open a path outside the page: a folder in the file manager, a file in its
// default app.

import { $, api, state } from "./base.js";
import { showToast } from "./copy.js";

export async function openPath(path) {
  const res = await api("/api/open", { method: "POST", body: JSON.stringify({ path }) })
    .catch((e) => ({ ok: false, error: e.message }));
  if (!res.ok) showToast(false, `${path}: ${res.error}`);
}

export function setupOpen() {
  $("opendir").onclick = () => openPath(state.path);
}
