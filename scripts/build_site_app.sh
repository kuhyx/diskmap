#!/bin/bash
# Build the browser version for https://kuhy.duckdns.org/apps/diskmap/.
# The same web/ UI, with site/backend.js answering its API calls in the page.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
out=build/site
rm -rf "$out"
mkdir -p "$out"
cp -r web/. site/{tree,backend}.js site/site.css "$out/"
rm "$out"/pc* # a web page cannot measure the PC
python3 - "$out/index.html" <<'PY'
import pathlib, re, sys
page = pathlib.Path(sys.argv[1])
html, n = re.subn(r'  <a id="topc".*?</a>\n', "", page.read_text(), flags=re.S)
assert n == 1, "the link to the PC page"
app = '<script type="module" src="app.js"></script>'
for old, new in (
    ("{{TOKEN}}", "site"),
    (app, '<link rel="stylesheet" href="site.css">\n<meta name="description" content="See what fills a folder.">\n'
          '<script type="module" src="backend.js"></script>\n' + app),
    ('  <div id="tools">\n', '  <div id="tools">\n' + pathlib.Path("site/bar.html").read_text()),
):
    assert html.count(old) == 1, old
    html = html.replace(old, new)
page.write_text(html)
PY
