#!/usr/bin/env python3
"""Behaviour tests for the results dashboard (Playwright + Chromium).

They run against a RUNNING dashboard and compare what the browser shows with what results.json says, so a
test fails when a value is wrong, not only when an element is missing.

    # 1. a results file (synthetic data for UI work: every number in it is invented)
    cd engine && go run ./cmd/mockresults -out ../results-mock          # isolated DUT, hardware energy
    #   add -shared-host for a run where the load generator shared the measured packages (estimates)
    #   add -power=false  for a host without RAPL
    # 2. the dashboard on it (from the dashboard directory, it reads views/ and components/ from there)
    cd dashboard && go run . ../results-mock/results.json
    # 3. the tests
    pip install playwright && playwright install chromium
    RESULTS=results-mock/results.json MODE=power python dashboard/tests/ui_test.py

MODE says what the served file contains: "power" (energy columns exist) or "nopower" (they must be left out).
BASE_URL (default http://127.0.0.1:3000) and ONLY=podium,tabs (a comma separated list of test names) are optional.
Every test runs in four profiles: desktop and 390 px phone, each in light and dark theme.
"""
import io
import json
import math
import os
import re
import sys
import time
import urllib.parse
import urllib.request

from playwright.sync_api import sync_playwright

BASE = os.environ.get("BASE_URL", "http://127.0.0.1:3000").rstrip("/")
RESULTS = os.environ.get("RESULTS", "")
MODE = os.environ.get("MODE", "power")
ONLY = {x for x in os.environ.get("ONLY", "").split(",") if x}
PROFILES = [("desktop-light", 1440, 900, "light"), ("desktop-dark", 1440, 900, "dark"),
            ("mobile-light", 390, 844, "light"), ("mobile-dark", 390, 844, "dark")]
PAGES = ["/", "/frameworks", "/orms", "/frameworks/plaintext", "/orms/orm_single", "/compare/frameworks",
         "/compare/orms", "/integrity", "/history", "/about"]

DATA = json.load(open(RESULTS, encoding="utf-8")) if RESULTS else None
ROWS = []  # (profile, test, ok, message)


class Ctx:
    def __init__(self, browser, profile, reduced=True):
        self.name, w, h, scheme = profile
        self.w, self.h, self.scheme = w, h, scheme
        self.ctx = browser.new_context(viewport={"width": w, "height": h}, color_scheme=scheme,
                                       reduced_motion="reduce" if reduced else "no-preference", device_scale_factor=2)
        self.pg = self.ctx.new_page()
        self.errors = []
        self.pg.on("pageerror", lambda e: self.errors.append("pageerror: %s" % e))
        self.pg.on("console", lambda m: self.errors.append("console.%s: %s" % (m.type, m.text)) if m.type == "error" else None)

    def open(self, path, wait=400):
        self.pg.goto(BASE + path, wait_until="networkidle")
        self.pg.wait_for_timeout(wait)
        return self.pg

    def close(self):
        self.ctx.close()


class Test:
    def __init__(self, name, profile):
        self.name, self.profile = name, profile

    def check(self, cond, msg):
        ROWS.append((self.profile, self.name, bool(cond), msg))
        return bool(cond)

    def skip(self, why):
        ROWS.append((self.profile, self.name, None, why))


# ------------------------------------------------------------------ oracle helpers (results.json)
def view_of(suite, language="", conns=0, level=0.0):
    s = DATA["suites"][suite]
    conns = conns or (s["connections"][0] if s["connections"] else 0)
    level = level or (s["levels"][0] if s["levels"] else 0.0)
    pick = None
    for v in s["views"]:
        if v["language"] != language or not v.get("report"):
            continue
        pick = pick or v
        if v["connections"] == conns and abs(v["level"] - level) < 1e-9:
            return v["report"]
    return pick["report"] if pick else None


def top3(suite):
    rep = view_of(suite)
    ents = sorted(rep["overall"]["entries"], key=lambda e: e["rank"])
    return ents[:3]


def wins(suite):
    """endpoint wins per implementation id: valid rows ranked 1 on capacity (what the dashboard's winners() counts)."""
    out = {}
    for ep in view_of(suite)["endpoints"]:
        for r in ep["rows"]:
            c = r["cells"].get("throughput_rps")
            if r["valid"] and c and c.get("value") is not None and c.get("rank") == 1:
                out[r["id"]] = out.get(r["id"], 0) + 1
    return out


def cell_value(suite, endpoint, row_id, key, language=""):
    for ep in view_of(suite, language)["endpoints"]:
        if ep["endpoint"] == endpoint:
            for r in ep["rows"]:
                if r["id"] == row_id:
                    c = r["cells"].get(key) or {}
                    return c.get("value")
    return None


def hue_of(png):
    """dominant hue (degrees) of the saturated pixels of a screenshot; None if there are none."""
    from PIL import Image
    import colorsys
    im = Image.open(io.BytesIO(png)).convert("RGBA")
    xs = []
    for r, g, b, a in getattr(im, "get_flattened_data", im.getdata)():
        if a < 200:
            continue
        h, s, v = colorsys.rgb_to_hsv(r / 255, g / 255, b / 255)
        if s > 0.55 and v > 0.35:
            xs.append(h * 360)
    if len(xs) < 20:
        return None
    # circular mean
    sx = sum(math.cos(math.radians(x)) for x in xs)
    sy = sum(math.sin(math.radians(x)) for x in xs)
    return math.degrees(math.atan2(sy, sx)) % 360


def hue_name(h):
    if h is None:
        return "none"
    if h < 15 or h >= 340:
        return "red"
    if 15 <= h < 45:
        return "orange"
    if 190 <= h < 255:
        return "blue"
    return "hue%d" % h


def visible(pg, sel):
    return pg.evaluate("(s) => { const e = document.querySelector(s); if (!e) return false; const r = e.getBoundingClientRect(); const cs = getComputedStyle(e); return cs.display !== 'none' && cs.visibility !== 'hidden' && r.width > 0 && r.height > 0; }", sel)


def parse_num(s):
    m = re.search(r"-?\d[\d,]*\.?\d*(?:e-?\d+)?", s.replace("\u2009", ""))
    return float(m.group(0).replace(",", "")) if m else None


# ------------------------------------------------------------------ tests
def t_overflow(b, profile):
    t, c = Test("overflow", profile[0]), Ctx(b, profile)
    for p in PAGES:
        pg = c.open(p, 250)
        sw = pg.evaluate("document.documentElement.scrollWidth")
        t.check(sw <= c.w, "%s scrollWidth %d <= viewport %d" % (p, sw, c.w))
    t.check(not c.errors, "no console/page errors (%s)" % c.errors[:3])
    c.close()


def t_podium(b, profile):
    t, c = Test("podium", profile[0]), Ctx(b, profile)
    if not DATA:
        return t.skip("RESULTS not given")
    pg = c.open("/")
    for suite, panel, tab in (("framework", ".board .p-fw", "hs-fw"), ("orm", ".board .p-orm", "hs-orm")):
        if suite not in DATA["suites"]:
            continue
        pg.click("label[for=%s]" % tab)
        pg.wait_for_timeout(200)
        t.check(visible(pg, panel + " .podium"), "%s podium visible after selecting its tab" % suite)
        want, wn = top3(suite), wins(suite)
        pods = pg.evaluate("""(p) => [...document.querySelectorAll(p + ' .pod')].map(e => ({cls: e.className, name: e.querySelector('b').textContent,
            score: e.querySelector('.pc').textContent, small: e.querySelector('small').textContent,
            use: e.querySelector('use').getAttribute('href'), x: e.getBoundingClientRect().left,
            step: e.querySelector('.step').getBoundingClientRect().height}))""", panel)
        t.check(len(pods) == len(want), "%s: %d pods for %d ranked entries" % (suite, len(pods), len(want)))
        for e in want:
            pod = next((x for x in pods if re.search(r"\bp%d\b" % e["rank"], x["cls"])), None)
            if not t.check(pod is not None, "%s: pod p%d exists" % (suite, e["rank"])):
                continue
            t.check(pod["name"] == e["name"], "%s p%d name %r == %r" % (suite, e["rank"], pod["name"], e["name"]))
            t.check(pod["score"] == "%.0f%%" % (e["score"] * 100), "%s p%d score %s == %.0f%%" % (suite, e["rank"], pod["score"], e["score"] * 100))
            t.check(pod["small"] == "%d endpoint wins" % wn.get(e["id"], 0), "%s p%d wins text %r (expected %d)" % (suite, e["rank"], pod["small"], wn.get(e["id"], 0)))
            t.check(pod["use"] == "#medal-%d" % e["rank"], "%s p%d medal symbol %s" % (suite, e["rank"], pod["use"]))
        if len(pods) == 3:
            byrank = {int(re.search(r"\bp(\d)\b", x["cls"]).group(1)): x for x in pods}
            t.check(byrank[2]["x"] < byrank[1]["x"] < byrank[3]["x"], "%s: podium order 2 - 1 - 3 from left to right" % suite)
            t.check(byrank[1]["step"] > byrank[2]["step"] > byrank[3]["step"] > 0, "%s: pedestal heights 1 > 2 > 3 (%s)" % (suite, [round(byrank[k]["step"]) for k in (1, 2, 3)]))
        # the medal artwork: 1 red, 2 blue, 3 orange (shot of the real rendered badge)
        try:
            for rank, want_hue in ((1, "red"), (2, "blue"), (3, "orange")):
                h = hue_of(pg.locator("%s .pod.p%d .mi.big" % (panel, rank)).first.screenshot())
                t.check(hue_name(h) == want_hue, "%s medal %d renders %s (hue %s)" % (suite, rank, want_hue, None if h is None else round(h)))
        except ImportError:
            t.skip("Pillow missing: medal colours not checked")
    c.close()


def t_tabs(b, profile):
    t, c = Test("tabs", profile[0]), Ctx(b, profile)
    pg = c.open("/")
    for pre, name in (("hs", "podium"), ("gl", "glance"), ("wn", "winners")):
        if not pg.query_selector("#%s-orm" % pre):
            continue
        t.check(pg.is_checked("#%s-fw" % pre), "%s: frameworks tab is selected first" % name)
        fw_vis = pg.evaluate("(p) => getComputedStyle(document.querySelector('#' + p + '-fw ~ .panels .p-fw, #' + p + '-fw ~ * .panels .p-fw')).display", pre)
        orm_vis = pg.evaluate("(p) => getComputedStyle(document.querySelector('#' + p + '-fw ~ .panels .p-orm, #' + p + '-fw ~ * .panels .p-orm')).display", pre)
        t.check(fw_vis != "none" and orm_vis == "none", "%s: only the frameworks panel is shown at first" % name)
        pg.click("label[for=%s-orm]" % pre)
        pg.wait_for_timeout(150)
        fw_vis = pg.evaluate("(p) => getComputedStyle(document.querySelector('#' + p + '-orm ~ .panels .p-fw, #' + p + '-orm ~ * .panels .p-fw')).display", pre)
        orm_vis = pg.evaluate("(p) => getComputedStyle(document.querySelector('#' + p + '-orm ~ .panels .p-orm, #' + p + '-orm ~ * .panels .p-orm')).display", pre)
        t.check(pg.is_checked("#%s-orm" % pre) and orm_vis != "none" and fw_vis == "none", "%s: clicking ORMs shows only the ORMs panel" % name)
        sel_bg = pg.evaluate("(p) => getComputedStyle(document.querySelector('label[for=' + p + '-orm]')).backgroundColor", pre)
        off_bg = pg.evaluate("(p) => getComputedStyle(document.querySelector('label[for=' + p + '-fw]')).backgroundColor", pre)
        t.check(sel_bg != off_bg, "%s: the selected tab is styled differently (%s vs %s)" % (name, sel_bg, off_bg))
        # the other tab groups must not move
        for other in ("hs", "gl", "wn"):
            if other != pre and pg.query_selector("#%s-fw" % other):
                t.check(pg.is_checked("#%s-fw" % other), "%s: switching does not touch the %s tabs" % (name, other))
        # keyboard: arrow keys move a radio group, and the focused tab shows a ring
        pg.focus("#%s-orm" % pre)
        pg.keyboard.press("ArrowLeft")
        pg.wait_for_timeout(100)
        t.check(pg.is_checked("#%s-fw" % pre), "%s: ArrowLeft selects the previous tab" % name)
        ring = pg.evaluate("(p) => { const l = document.querySelector('label[for=' + p + '-fw]'); const s = getComputedStyle(l); return s.outlineStyle + ' ' + s.outlineWidth; }", pre)
        t.check(not ring.startswith("none") and not ring.endswith(" 0px"), "%s: focus ring on the focused tab (%s)" % (name, ring))
    c.close()


SCATTER_JS = """(sel) => {
  const host = document.querySelector(sel); if (!host) return {error: 'no host'};
  const svg = host.querySelector('svg'); if (!svg) return {error: 'no svg'};
  const r = svg.getBoundingClientRect(), vb = svg.viewBox.baseVal, card = host.closest('.card').getBoundingClientRect();
  return {w: r.width, left: r.left, right: r.right, vbw: vb.width, vbh: vb.height, dataW: host.getAttribute('data-w'), cardW: card.width, cardLeft: card.left, cardRight: card.right,
    payload: host.getAttribute('data-payload'),
    circles: [...svg.querySelectorAll('circle')].map(c => ({cx: +c.getAttribute('cx'), cy: +c.getAttribute('cy'), r: +c.getAttribute('r'), title: (c.querySelector('title') || {}).textContent || ''})),
    labels: [...svg.querySelectorAll('text.pl')].map(t => { const b = t.getBoundingClientRect(); return {text: t.textContent, left: b.left, right: b.right}; })};
}"""


def t_scatter(b, profile):
    t, c = Test("scatter", profile[0]), Ctx(b, profile)
    pg = c.open("/")
    for suite, tab in (("framework", "gl-fw"), ("orm", "gl-orm")):
        if suite not in DATA["suites"] if DATA else False:
            continue
        pg.click("label[for=%s]" % tab)
        pg.wait_for_timeout(500)  # a chart that was drawn while hidden must be redrawn when its tab opens
        sel = ".glance .panels .p-%s .scatter" % ("fw" if suite == "framework" else "orm")
        s = pg.evaluate(SCATTER_JS, sel)
        if not t.check("error" not in s, "%s scatter drawn (%s)" % (suite, s.get("error"))):
            continue
        pts = json.loads(urllib.parse.unquote(s["payload"]))["points"]
        t.check(len(s["circles"]) == len(pts), "%s: %d circles for %d points" % (suite, len(s["circles"]), len(pts)))
        scale = s["w"] / s["vbw"]
        t.check(0.95 <= scale <= 1.05, "%s: drawn at its natural size, not scaled by CSS (scale %.2f, svg %dpx wide, data-w %s)" % (suite, scale, s["w"], s["dataW"]))
        t.check(s["right"] <= s["cardRight"] + 1 and s["left"] >= s["cardLeft"] - 1, "%s: chart stays inside its card" % suite)
        t.check(all(0 <= k["cx"] <= s["vbw"] and 0 <= k["cy"] <= s["vbh"] for k in s["circles"]), "%s: every point lies inside the chart" % suite)
        t.check(all(l["left"] >= s["left"] - 1 and l["right"] <= s["right"] + 1 for l in s["labels"]), "%s: no label is cut off at the chart edge" % suite)
        missing = [p["name"] for p in pts if not any(k["title"].startswith("%s (%s):" % (p["name"], p["lang"])) for k in s["circles"])]
        t.check(not missing, "%s: every implementation of the payload has its tooltip (missing %s)" % (suite, missing))
        t.check(all("p99" in k["title"] for k in s["circles"]), "%s: tooltips carry the p99 value" % suite)
    # a width change redraws the chart
    pg.click("label[for=gl-fw]")
    other = 390 if c.w > 600 else 1100
    before = pg.evaluate("document.querySelector('.glance .p-fw .scatter').getAttribute('data-w')")
    pg.set_viewport_size({"width": other, "height": c.h})
    pg.wait_for_timeout(700)
    after = pg.evaluate("document.querySelector('.glance .p-fw .scatter').getAttribute('data-w')")
    t.check(before != after, "scatter is redrawn when the window width changes (%s -> %s)" % (before, after))
    c.close()


def t_donut(b, profile):
    t, c = Test("donut", profile[0]), Ctx(b, profile)
    if not DATA:
        return t.skip("RESULTS not given")
    pg = c.open("/")
    for suite, tab, p in (("framework", "gl-fw", "fw"), ("orm", "gl-orm", "orm")):
        pg.click("label[for=%s]" % tab)
        pg.wait_for_timeout(300)
        want = {}
        for ep in view_of(suite)["endpoints"]:
            for r in ep["rows"]:
                cc = r["cells"].get("throughput_rps")
                if r["valid"] and cc and cc.get("value") is not None and cc.get("rank") == 1:
                    want[r["language"]] = want.get(r["language"], 0) + 1
        d = pg.evaluate("""(p) => { const h = document.querySelector('.glance .p-' + p + ' .donut'); const items = [...h.querySelectorAll('.dl span')].map(s => s.textContent);
            const slices = h.querySelectorAll('svg circle').length - 1; const centre = [...h.querySelectorAll('svg text')][0].textContent; return {items, slices, centre}; }""", p)
        t.check(d["slices"] == len(want), "%s donut: %d slices for %d winning languages" % (suite, d["slices"], len(want)))
        t.check(d["centre"] == str(sum(want.values())), "%s donut centre %s == total wins %d" % (suite, d["centre"], sum(want.values())))
        got = {re.sub(r"\s*\u00b7.*", "", i).lower(): int(i.split("\u00b7")[-1]) for i in d["items"]}
        t.check(sorted(got.values()) == sorted(want.values()), "%s donut legend counts %s == %s" % (suite, sorted(got.values()), sorted(want.values())))
    c.close()


def t_countup(b, profile):
    t = Test("countup", profile[0])
    # reduced motion: the final numbers are on screen from the first frame and nothing ever shows 0
    c = Ctx(b, profile, reduced=True)
    pg = c.open("/")
    stats = pg.evaluate("[...document.querySelectorAll('[data-countup]')].map(e => e.textContent)")
    html = urllib.request.urlopen(BASE + "/").read().decode("utf-8")
    server = re.findall(r"<b data-countup[^>]*>([^<]*)</b>", html)
    t.check(stats == server and len(stats) >= 4, "reduced motion: numbers equal the server-rendered %s (got %s)" % (server, stats))
    c.close()
    # normal motion: counts up from 0, monotonic, ends exactly on the server value, only once the number is visible
    c = Ctx(b, profile, reduced=False)
    c.pg.add_init_script("""window.__cu = []; document.addEventListener('DOMContentLoaded', () => { const els = [...document.querySelectorAll('[data-countup]')]; const t0 = performance.now();
        (function tick() { window.__cu.push(els.map(e => e.textContent)); if (performance.now() - t0 < 20000) requestAnimationFrame(tick); })(); });""")
    pg = c.open("/", 300)
    first_visible = pg.evaluate("""[...document.querySelectorAll('[data-countup]')].map(e => { const r = e.getBoundingClientRect(); return r.top < innerHeight * 0.9 && r.bottom > 0; })""")
    pg.wait_for_timeout(1800)
    before = pg.evaluate("window.__cu")  # one snapshot, taken before anything is scrolled
    for i in range(len(server)):
        if not first_visible[i]:
            seq_before = [row[i] for row in before]
            t.check(all(v == server[i] for v in seq_before), "stat %d starts below the fold: it must not count before it is seen (%s...)" % (i, seq_before[:3]))
    for i in range(len(server)):
        if not first_visible[i]:
            pg.locator("[data-countup]").nth(i).scroll_into_view_if_needed()
            pg.wait_for_timeout(1700)
    rows = pg.evaluate("window.__cu")
    for i, final in enumerate(server):
        seq = [row[i] for row in rows]
        nums = [parse_num(v) for v in seq]
        target = parse_num(final)
        t.check(seq[-1] == final, "stat %d ends on the exact server text %r (last %r)" % (i, final, seq[-1]))
        if target is not None and target >= 3:
            inner = [n for n in nums if n is not None and 0 < n < target]
            t.check(len(inner) >= 1 or 0 in nums, "stat %d visibly counts up before it ends (saw %d intermediate values)" % (i, len(inner)))
        # once counting, the value never goes backwards (the leading frames may still show the final value)
        run = nums[next((k for k, v in enumerate(seq) if v == "0"), len(seq)):]
        t.check(all(run[k] <= run[k + 1] for k in range(len(run) - 1)), "stat %d never counts backwards" % i)
        t.check(not any("NaN" in v for v in seq), "stat %d never shows NaN" % i)
    c.close()


def t_theme(b, profile):
    t, c = Test("theme", profile[0]), Ctx(b, profile)
    pg = c.open("/")
    first = pg.evaluate("document.documentElement.getAttribute('data-theme')")
    t.check(first == c.scheme, "starts in the system theme (%s)" % first)
    bg0 = pg.evaluate("getComputedStyle(document.body).backgroundColor")
    pg.click("[data-theme-toggle]")
    pg.wait_for_timeout(150)
    now = pg.evaluate("document.documentElement.getAttribute('data-theme')")
    bg1 = pg.evaluate("getComputedStyle(document.body).backgroundColor")
    t.check(now != first and bg0 != bg1, "the toggle switches theme and background (%s -> %s)" % (first, now))
    pg.reload(wait_until="networkidle")
    t.check(pg.evaluate("document.documentElement.getAttribute('data-theme')") == now, "the choice survives a reload")
    c.close()


def t_language_medals(b, profile):
    t, c = Test("lang-medals", profile[0]), Ctx(b, profile)
    if not DATA:
        return t.skip("RESULTS not given")
    langs = DATA["suites"]["framework"]["languages"]
    lang = "node" if "node" in langs else langs[0]
    pg = c.open("/frameworks/plaintext?lang=%s" % lang)
    rows = pg.evaluate("""[...document.querySelectorAll('table[data-sortable] tbody tr')].map(tr => ({lang: tr.querySelector('.lang').textContent,
        medal: (tr.querySelector('td.cell use') || {getAttribute: () => ''}).getAttribute('href'), v: tr.querySelector('td.cell').dataset.v}))""")
    t.check(len(rows) > 0 and all(r["lang"] == lang for r in rows), "language filter keeps only %s rows (%d)" % (lang, len(rows)))
    ranked = sorted([r for r in rows if r["v"]], key=lambda r: -float(r["v"]))
    exp = ["#medal-1", "#medal-2", "#medal-3"]
    for k, r in enumerate(ranked[:3]):
        t.check(r["medal"] == exp[k], "within %s the number %d capacity gets %s (got %s)" % (lang, k + 1, exp[k], r["medal"]))
    c.close()


def t_energy(b, profile):
    t, c = Test("energy", profile[0]), Ctx(b, profile)
    # Energy methodology v3: only hardware-derived energy and independent AC-meter readings are shown.
    key_req, key_op = "energy_per_success_j", "attributed_energy_per_operation_j"
    bad = re.compile(r"\b(NaN|undefined|Infinity|\[object)\b")
    for p in PAGES:
        txt = c.open(p, 200).inner_text("body")
        t.check(not bad.search(txt), "%s shows no NaN / undefined / Infinity" % p)

    def headers(pg):
        return pg.evaluate("[...document.querySelectorAll('table thead th')].map(th => ({label: th.childNodes[0] ? th.childNodes[0].textContent.trim() : '', unit: (th.querySelector('small') || {textContent: ''}).textContent.trim()}))")

    if MODE == "power" and DATA:
        # endpoint page of a framework: Energy / request in mJ, values = J x 1000
        pg = c.open("/frameworks/plaintext")
        hd = headers(pg)
        idx = next((i for i, h in enumerate(hd) if h["label"].startswith("Energy / request")), -1)
        t.check(idx >= 0 and hd[idx]["unit"] == "mJ", "framework endpoint page has an 'Energy / request' column in mJ (%s)" % hd)
        t.check(not any(h["label"].startswith("Energy / DB op") for h in hd), "framework page has no per-database-operation column")
        t.check(not any(h["label"].startswith("Est. attribution") for h in hd),
                "deprecated CPU-share request/power estimates are hidden (%s)" % [h["label"] for h in hd])
        t.check(not any(h["label"] in ("Package energy", "Dynamic energy", "Package power") for h in hd),
                "absolute window energies stay in the comparison charts, not the endpoint table (%s)" % [h["label"] for h in hd])
        if idx >= 0:
            cells = pg.evaluate("""(i) => [...document.querySelectorAll('table[data-sortable] tbody tr')].map(tr => ({name: tr.querySelector('.name').childNodes[1].textContent.trim() || tr.querySelector('.name').textContent,
                text: tr.querySelectorAll('td')[i].innerText.trim(), v: tr.querySelectorAll('td')[i].dataset.v}))""", idx)
            ok = 0
            for row in view_of("framework")["endpoints"]:
                if row["endpoint"] != "plaintext":
                    continue
                for r in row["rows"]:
                    j = (r["cells"].get(key_req) or {}).get("value")
                    if j is None:
                        continue
                    shown = next((x for x in cells if x["name"].startswith(r["name"])), None)
                    if shown and parse_num(shown["text"]) is not None:
                        exp = j * 1000
                        ok += abs(parse_num(shown["text"]) - exp) <= 0.006 * abs(exp)
            t.check(ok >= 3, "energy cells equal results.json joules x 1000 (%d rows matched)" % ok)
        # ORM page: both columns
        hd = headers(c.open("/orms/orm_single"))
        t.check(any(h["label"].startswith("Energy / request") and h["unit"] == "mJ" for h in hd) and any(h["label"].startswith("Energy / DB op") and h["unit"] == "mJ" for h in hd),
                "ORM endpoint page has Energy / request and Energy / DB op, both in mJ (%s)" % [h["label"] + h["unit"] for h in hd])
        # compare page
        ids = ",".join(e["id"] for e in view_of("framework")["overall"]["entries"][:3])
        pg = c.open("/compare/frameworks?impl=%s&endpoint=plaintext&metric=%s" % (ids, key_req))
        hd = headers(pg)
        t.check(any(h["label"].startswith("Energy / request") and h["unit"] == "mJ" for h in hd), "compare page table has 'Energy / request' in mJ (%s)" % [h["label"] for h in hd])
        payload = pg.evaluate("(() => { const f = document.querySelector('figure[data-chart=bar]'); return f ? f.getAttribute('data-payload') : ''; })()")
        t.check(payload != "" and json.loads(urllib.parse.unquote(payload)).get("unit") == "mJ", "compare bar chart is labelled mJ")
        shown = pg.evaluate("[...document.querySelectorAll('.tbl tbody tr')].map(tr => ({name: tr.querySelector('.name').textContent, cells: [...tr.querySelectorAll('td.cell b')].map(b => b.textContent)}))")
        t.check(len(shown) == 3, "compare page lists the three chosen implementations")
        t.check(pg.evaluate("document.querySelectorAll('.insights li').length") >= 1 and "mJ" in pg.inner_text(".insights"), "the takeaway sentence quotes mJ")
        pg = c.open("/compare/orms?endpoint=orm_single&metric=%s" % key_op)
        t.check(pg.evaluate("document.querySelectorAll('figure[data-chart]').length") >= 1 and not pg.query_selector(".notice.warn"), "ORM compare by energy per database operation draws charts")
        # landing page
        lt = c.open("/").inner_text(".glance")
        t.check("mJ" in lt, "landing page shows energy in mJ")
        t.check("Measurement:" in lt, "the landing page states the energy measurement quality")
        quality = (DATA.get("energy") or {}).get("quality", "")
        if quality == "shared_host_estimate":
            t.check("ESTIMATE" in lt.upper(),
                    "a shared-host run is labelled an estimate on the landing page")
        elif quality == "isolated_dut_hardware":
            t.check("hardware counters" in lt, "an isolated-DUT run says it used hardware counters")
        # No RAPL-derived metric may ever be called exact application energy.
        about = c.open("/about").inner_text("body")
        for forbidden in ("exact application energy", "exact process energy"):
            t.check(forbidden not in about.lower(), "the methodology page never claims %r" % forbidden)
        t.check("not per-process energy" in about.lower() or "not</b> per-process" in about.lower(),
                "the methodology page states that package energy is not per-process energy")
    elif MODE == "nopower":
        for p, what in (("/frameworks/plaintext", "framework endpoint page"), ("/orms/orm_single", "ORM endpoint page")):
            labels = [h["label"] for h in headers(c.open(p))]
            t.check(not any(l.startswith("Energy") or l.startswith("Est. attribution") for l in labels),
                    "%s leaves the energy columns out (%s)" % (what, labels))
        pg = c.open("/compare/frameworks?endpoint=plaintext")
        labels = [h["label"] for h in headers(pg)]
        t.check(not any(l.startswith("Energy") or l.startswith("Est. attribution") for l in labels),
                "compare page leaves empty energy columns out (%s)" % labels)
        tabs = pg.evaluate("[...document.querySelectorAll('.controls .tab')].map(a => a.textContent.trim())")
        t.check(not any(x.startswith("Energy") or x == "Power" for x in tabs), "compare page does not offer energy metrics nobody measured (%s)" % tabs)
        lt = c.open("/").inner_text(".glance")
        t.check("RAPL" in lt, "landing page explains why there is no energy figure")
    c.close()


TESTS = [("overflow", t_overflow), ("podium", t_podium), ("tabs", t_tabs), ("scatter", t_scatter), ("donut", t_donut),
         ("countup", t_countup), ("theme", t_theme), ("lang-medals", t_language_medals), ("energy", t_energy)]


def main():
    with sync_playwright() as p:
        b = p.chromium.launch()
        for name, fn in TESTS:
            if ONLY and name not in ONLY:
                continue
            for prof in PROFILES:
                try:
                    fn(b, prof)
                except Exception as e:  # a crashed test is a failed test, never a silent pass
                    import traceback
                    ROWS.append((prof[0], name, False, "test crashed: %s\n%s" % (e, traceback.format_exc(limit=3))))
        b.close()
    fails = [r for r in ROWS if r[2] is False]
    skips = [r for r in ROWS if r[2] is None]
    for prof, name, ok, msg in ROWS:
        if ok is False:
            print("FAIL [%s] %s: %s" % (prof, name, msg))
    for prof, name, ok, msg in skips:
        print("SKIP [%s] %s: %s" % (prof, name, msg))
    per = {}
    for prof, name, ok, msg in ROWS:
        per.setdefault(name, [0, 0])[0 if ok else 1] += 1 if ok is not None else 0
    print("\n%d checks: %d passed, %d failed, %d skipped" % (len(ROWS), len(ROWS) - len(fails) - len(skips), len(fails), len(skips)))
    for name, _ in TESTS:
        if name in per:
            print("  %-12s %3d passed %3d failed" % (name, per[name][0], per[name][1]))
    sys.exit(1 if fails else 0)


if __name__ == "__main__":
    main()
