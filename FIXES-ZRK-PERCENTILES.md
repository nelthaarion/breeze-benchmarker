> Historical audit: the checks below were performed on v3.0.1. The current runtime pin is v3.0.5; see FIXES-ZRK-3.0.5.md.

# Zrk percentile audit and fix

## Answer

**Yes: one Zrk v3.0.1 invocation emits p50, p90 and p99 together.** They are queries of the same final latency histogram, not separate load tests.

Audited upstream tag: `v3.0.1`, commit `518e5d2f2a2da91d148100312722d9ee6ce76667`, matching the benchmark engine's pinned release. No Zrk upgrade is required.

### Primary-source evidence

- [Pinned JSON writer, src/report.zig lines 245–253](https://github.com/zoxy-io/zrk/blob/518e5d2f2a2da91d148100312722d9ee6ce76667/src/report.zig#L245-L253): emits `latency_us.p50`, `p75`, `p90`, `p99`, `p99_9`, `p99_99` by calling `valueAtPercentile()` on the same `h` histogram.
- [Pinned timeseries writer](https://github.com/zoxy-io/zrk/blob/518e5d2f2a2da91d148100312722d9ee6ce76667/src/report.zig#L395): each interval also contains p50/p90/p99 together. Interval percentiles must not be averaged to manufacture a whole-run percentile; use the final summary.
- [Pinned HDR-file writer](https://github.com/zoxy-io/zrk/blob/518e5d2f2a2da91d148100312722d9ee6ce76667/src/main.zig#L346-L354): scales microseconds to milliseconds for the `.hgrm` text artifact.
- [Public documentation](https://zoxy.io/zrk/) also shows all three fields in a single JSON response.

The final summary is conceptually:

```json
{"latency_us":{"p50":251,"p90":471,"p99":1913}}
```

Those sample numbers become 0.251, 0.471 and 1.913 ms in the benchmark's stored metric maps. They are documentation/test fixture values, not new measurements made during this repair.

## What the benchmarker was actually doing

Trace:

1. `engine/internal/zrk/zrk.go`: executes one process per warm-up or measured run, requesting summary JSON, timeseries and HDR output together.
2. `engine/internal/zrk/parse.go`: **already parsed all three** into `Result.P50`, `.P90` and `.P99`.
3. `engine/internal/runner/measure.go`: persisted p50, p95 and p99, but **dropped parsed p90**.
4. `model.MetricOrder`, comparison reports and the dashboard had no p90 metric, so it could not appear in aggregation, CSV or published tables/charts.

**No per-percentile duplicate load tests were found.** In particular:

- `cfg.LoadLevels = [0.5, 0.9]` means offered rates of **50% and 90% of reference throughput**, not p50 and p90 latency.
- `runner.phaseB` loops over these load levels and rounds, not latency percentiles. Every round already yields a full distribution at that specific load.
- The warm-up invocation intentionally precedes a distinct measured invocation. Removing it would change the measurement protocol; it is not a duplicate p50/p90 test.

Consequently the fix retains both offered-load scenarios and the warm-up; it does not destroy useful measurements based on a numeric naming coincidence. For example at a reference capacity of 10,000 req/s, one scenario measures all percentiles at 5,000 req/s and the other measures all percentiles at 9,000 req/s.

## Changes

- Added `latency_p90_ms` to the metric model, units and ordered export list.
- One centralized latency conversion loop writes p50/p90/p99 **from the same `zrk.Result` into the same round**. Average and the existing p95 remain supported. The conversion from microseconds to milliseconds happens once per metric.
- Removed duplicated latency-key lists across the corrected/backpressured/closed-mode branches. All latency metrics now share the same validity checks, including non-finite values.
- Added p90 to round aggregation (via `MetricOrder`), JSON data, CSV, published comparison report cells, dashboard metric selection, endpoint tables and the combined percentile chart. Both framework and ORM suites are covered.
- The chart shows p50, p90, p95 and p99 together. Retaining p95 avoids breaking existing users/data; it does not require another Zrk invocation.
- Preserved CO-correction safeguards: closed-loop capacity latencies are not advertised as corrected/comparable fixed-rate metrics; missed offered-load schedules mark all relevant latencies unavailable. Missing p90 is unavailable, never synthesized from p50/p99.
- Removed an actual redundant operation: the HDR artifact was read from disk twice, once for p95 and again for raw archival. It is now read once and reused. Native p50/p90/p99 come directly from JSON and work without the HDR file.
- Fixed p95 checkpoint selection to track the closest qualifying percentile rather than depend on row order; invalid/non-finite HDR rows are rejected. This remains extraction from the rendered HDR checkpoint distribution, not a new percentile load test or reconstruction of Zrk's native histogram.
- Bumped fingerprint method versions to frameworks 6 / ORMs 7. Existing saved runs lack the new p90 data; partial mode must not silently reuse them as if p90 had been collected. Old results are not retroactively filled with invented numbers. Fresh runs provide the complete dataset. The public JSON schema remains compatible: the metric is an additive map entry.
- Mock data generator now includes p90, explicitly synthetic as before.

## Tests performed

- Engine: `go vet ./...`; `go test -p 1 -count=1 ./...` passed.
- Dashboard: `go vet ./...`; `go test -count=1 ./...`; build passed.
- A fake-Zrk process regression test counts **exactly one invocation** and verifies p50/p90/p99 all arrive together, even without an HDR artifact.
- Runner tests verify p50/p90/p99 are stored together in ms, aggregate together, remain unavailable in closed/client-backpressured cases, and do not invent missing p90.
- Pipeline regression test traces one round through run JSON round-trip, aggregate, published views and CSV for **both suites**, checking values and absence of duplicate CSV columns.
- Chromium tests passed for desktop/mobile and both suites: p50/p90/p99 table columns and the combined p50/p90/p95/p99 chart.
- Existing SPA regression suite passed all four desktop/mobile, light/dark profiles against the updated dashboard.
- Patch clean-apply checks are performed before delivery.

**Limit:** these checks use upstream source, Go tests, a fake executable for process-contract testing, and synthetic dashboard data. No real Zrk performance run or Docker/database benchmark is claimed.

## Patch files

- `zrk-percentiles.patch`: incremental patch on top of the previous SPA/version fixes from this conversation.
- `breeze-benchmarker-fixes-v2.patch`: combined previous repairs + this percentile fix, based on original repository commit `b615dc2`. Use this instead of applying both patches to a clean checkout.

For an already-patched checkout:

```sh
git apply --check /path/to/zrk-percentiles.patch
git apply /path/to/zrk-percentiles.patch
```

For an original checkout at `b615dc2`:

```sh
git apply --check /path/to/breeze-benchmarker-fixes-v2.patch
git apply /path/to/breeze-benchmarker-fixes-v2.patch
```

Then run your normal verification/benchmark workflow. Rebuild runner and dashboard images; the next partial benchmark remeasures results whose method fingerprints are obsolete. Merely re-exporting old aggregates cannot recover p90 that was never persisted there (although old native raw summary artifacts may contain it).
