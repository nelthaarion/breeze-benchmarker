# Results dashboard — Breeze edition (redesigned UI)

Results dashboard for the benchmark platform, written with the **Breeze framework**
(`github.com/nelthaarion/breeze/v2`) and its SPA template engine: a layout, per-page
views and reusable components under `views/` and `components/`.

The dashboard is **standalone and read-only**. Its only input is `results.json`, the file
the benchmark runner writes when a run completes (default `/data/results.json`, or the
first command line argument). It has no connection to the runner, Docker or a database.
The file is re-read whenever it changes, so new results show up without a restart.

## What changed in this redesign

- **Go code untouched** — `main.go`, `data.go`, `viewmodels.go`, `compare.go`, `Dockerfile`
  and `tests/` are byte-identical to the original. Same routes, same filters, same numbers.
- **All templates rewritten** — every view in `views/` and every component in
  `components/` (except the medal artwork in `components/medals.html`, kept pixel-exact)
  with the same template actions and the same DOM hooks the scripts and the UI tests
  rely on (`#hs/gl/wn-*` radio tabs, `.podium`/`.pc`/`.step`, `data-countup`,
  `data-chart`/`data-payload`, `table[data-sortable]`, `data-heat-toggle`,
  `data-filter`/`data-item`, `[data-nav]`, `[data-theme-toggle]`).
- **Styling** lives in `components/styles.html` (vanilla CSS, no frameworks):
  warm-paper light theme + aurora-obsidian dark theme (follows the system until toggled),
  Space Grotesk / Inter / JetBrains Mono, animated podium, heat map, champions, picker
  tokens and chart entrances — all disabled under `prefers-reduced-motion`.
- **Behaviour** in `components/scripts.html` is unchanged (charts, sorting, filters,
  count-up, theme, dropdowns).

## Run it

```sh
cd dashboard
go run . /path/to/results.json        # or: DASHBOARD_DATA=/data/results.json go run .
# open http://127.0.0.1:3000  (DASHBOARD_PORT to change)
```

Docker:

```sh
docker build -t dashboard ./dashboard
docker run -p 3000:3000 -v "$PWD/results:/data:ro" dashboard
```

## UI tests

```sh
cd engine && go run ./cmd/mockresults -out ../results-mock
cd dashboard && go run . ../results-mock/results.json
pip install playwright && playwright install chromium
RESULTS=results-mock/results.json MODE=power python dashboard/tests/ui_test.py
```

## Files

```
dashboard/
  main.go  data.go  viewmodels.go  compare.go   # logic (unchanged)
  views/     layout home suite endpoint compare integrity history about error
  components/  styles scripts nav footer medals lanes tabs search badge kv integrity
  tests/     ui_test.py
```
