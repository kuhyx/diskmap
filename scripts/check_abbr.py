"""Fail when an abbreviation first shows on a page without its long form.

WCAG 2.2, 3.1.4 (AAA): the shared gate cannot measure it. Takes the address of
a running diskmap. Exit 1: a fault was found. Exit 2: nothing was measured.
"""

import os
import sys

from playwright.sync_api import Error, sync_playwright

# The browser the shared gate (wcag_dart) looks with: playwright's own is not
# installed on every machine.
BROWSER = "/usr/local/bin/chromium"

LONG = {
    "CPU": "processor",
    "RAM": "memory",
    "GPU": "graphics processor",
    "PID": "process number",
    "SSD": "solid-state drive",
}
# The page, and what shows that it has drawn.
VIEWS = {
    "/": "body",
    "/pc.html#cpu/1h": 'body[data-drawn="cpu/1h"]',
    "/pc.html#heat/1h": 'body[data-drawn="heat/1h"]',
    "/pc.html#procs/1h": 'body[data-drawn="procs"] #rows tr',
}
# The abbreviations that are on the screen, and those without the long form:
# at the first place that shows one, and in each spoken label that has one.
FAULTS = r"""(long) => {
  const seen = [], faults = [];
  const shown = (el) => el.getClientRects().length && !el.closest("script, style");
  for (const [short, words] of Object.entries(long)) {
    const word = new RegExp(`\\b${short}\\b`), tells = (s) => s.toLowerCase().includes(words);
    const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const el = node.parentElement;
      if (!word.test(node.data) || !shown(el)) continue;
      const box = el.closest("button, a, th, td, dt, #legend > span, #legend2 > span") ?? el;
      seen.push(short);
      if (!tells(box.textContent)) faults.push(`${short} in "${box.textContent}"`);
      break;
    }
    for (const el of document.querySelectorAll("[aria-label]")) {
      const label = el.getAttribute("aria-label");
      if (word.test(label) && !tells(label)) faults.push(`${short} in the label "${label}"`);
    }
  }
  return { seen, faults };
}"""


def look(url: str) -> tuple[list[str], set[str]]:
    faults, seen = [], set()
    with sync_playwright() as play:
        browser = play.chromium.launch(executable_path=BROWSER)
        for view, drawn in VIEWS.items():
            page = browser.new_page()
            page.goto(url + view)
            page.wait_for_selector(drawn, state="attached")
            found = page.evaluate(FAULTS, LONG)
            seen.update(found["seen"])
            faults += [f"{view}: {fault}" for fault in found["faults"]]
            page.close()
        browser.close()
    return faults, seen


def main(url: str) -> int:
    if not os.access(BROWSER, os.X_OK):
        print(f"check_abbr: NOT CHECKED, no browser at {BROWSER}", file=sys.stderr)
        return 2
    try:
        faults, seen = look(url)
    except Error as error:
        print(f"check_abbr: NOT CHECKED, the browser failed: {error}", file=sys.stderr)
        return 2
    # A page that drew nothing would pass by saying nothing.
    faults += [f"{short} was on no page" for short in ("CPU", "RAM", "GPU", "PID") if short not in seen]
    for fault in faults:
        print(f"abbreviation without its long form (WCAG 3.1.4): {fault}", file=sys.stderr)
    print(f"abbreviations seen: {', '.join(sorted(seen))}; faults: {len(faults)}")
    return 1 if faults else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1]))
