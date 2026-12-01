# SPA navigation repair — fresh clone 8c67d1f

## Sources reviewed

Fresh clones:
- benchmarker: https://github.com/nelthaarion/breeze-benchmarker at 8c67d1f (`update zrk version and orm measurements`).
- Breeze: https://github.com/nelthaarion/breeze at 63cdb2d; reviewed template.go and spa.js.
- Dashboard dependency remains Breeze v2.3.0; also reviewed that tag's actual spa.js (tag commit b945116), rather than assuming main and the installed dependency behave identically.

Breeze RenderView injects its runtime, supports X-Breeze-Partial requests and swaps the app region. Its runtime exposes breeze.navigate and dispatches breeze:navigate. The dashboard already uses RenderView and #breeze-app correctly.

## Root cause

The fresh benchmarker still contained this handler in dashboard/components/scripts.html:

```javascript
window.addEventListener('click', function (e) {
  // ... same-origin link checks ...
  e.preventDefault();
  e.stopImmediatePropagation();
  window.location.assign(u.href);
}, true);
```

The capture-phase handler runs before Breeze's document-level click handler. It deliberately stops propagation and performs a full document navigation. Tabs, filters and picker options styled as buttons are anchors, so they also reload the document. This is dashboard code overriding Breeze, not evidence of a broken framework template renderer.

## Changes

- Eligible internal link clicks call the public breeze.navigate API, preserving query strings.
- Modifier clicks, targets, downloads, hashes and SPA opt-outs retain native browser behavior. The adapter shields these from the pinned runtime's broader delegated handler.
- Identical destinations do not reload or create duplicate route entries; same-route anchors retain native scrolling.
- The leaving route's scroll position is saved before using the public navigation API.
- On breeze:navigate, synchronize title, initialize widgets, update active navigation and close the mobile menu.
- Use Breeze's supported __BREEZE_NO_PATCH__ switch to replace route children inside #breeze-app rather than morph dashboard-generated SVG/data-ready widget state into a new route. This is still a partial SPA swap, not a document refresh.
- Send Cache-Control: no-store for rendered pages so Breeze does not keep stale results fragments after results.json changes.
- Keep the pinned Breeze version; no framework source or dependency upgrade is needed for this repair.

## Verification

Original server, fresh clone: real Frameworks navigation produced a second `document` request and erased `window.__sentinel`.

Fixed server:
- New SPA regression passes at 1440/390 pixels in light/dark: 14 partial requests per profile, no additional document requests, preserved in-memory marker and no JavaScript page errors.
- Includes actual main-nav link, mobile burger, actual picker link, query navigation, search Enter, theme button, back/forward, identical URL, same-route hash, Ctrl-click, title and active-navigation assertions.
- Existing percentile browser regression: both suites, both widths PASS.
- Dashboard go vet and tests PASS; dashboard build PASS.
- Existing podium/tab browser subset: 260/272 checks pass. All 12 failures concern selected-tab background styling. Running the tab subset on the untouched original server reproduces the same 12 failures (84/96 pass). These are pre-existing visual failures, not claimed fixed by this navigation patch.

Browser data is synthetic mockresults output, not benchmark results. No real database workload was run for this dashboard-only change.

Logs:
- /home/user/spa-reclone-verification.log
- /home/user/spa-reclone-baseline-tabs.log

Apply the supplied patch to clean benchmarker commit 8c67d1f and rebuild/restart the dashboard. Do not reapply the older all-in-one patches: this clone already contains the ORM/Zrk work.
