# High-accuracy Linux energy benchmarking — audit and redesign

Energy methodology **`breeze-energy/3`**. Method versions: frameworks `6 → 7`, ORMs `8 → 9`.
Dashboard schema `2 → 3`. Patch: `patches/energy-isolated-dut-v3.patch`.

---

## 1. Audit of the previous implementation

Every path below was read in the code, not taken from the README. Where the README disagreed with the
code, the code is quoted.

### 1.1 How Zrk's CPU consumption entered the measurements

Zrk ran on the same host as the SUT (`measure.go:invokeOnce` → `zrk.Run`, same process tree as the
runner). It entered the old numbers through **three** separate paths:

| path | mechanism | effect |
|---|---|---|
| **raw energy metrics** | `sampler.energy` accumulated whole-host RAPL joules while Zrk ran (`sampler.go:112-119`); `buildRound` divided that by the SUT's successful requests for `energy_per_request_j` (`measure.go:230`) | Zrk's own draw was billed to the SUT one-for-one |
| **attribution denominator** | `share = cpuSeconds / hostBusySeconds`, where `hostBusySeconds` came from `/proc/stat` and therefore contained Zrk (`procstat.go:18-24`, `measure.go:87`) | the share was depressed by roughly `zrkCPU / totalBusyCPU`; with Zrk at 2–8 cores this is a 30–60 % under-report, and it varies with how hard Zrk had to work for each implementation |
| **dynamic energy pool** | `dynamic = windowJ − idleW·dur` (`measure.go:83`) included the energy Zrk itself caused; the share then redistributed a fraction of *Zrk's* energy onto the SUT | contamination, not merely dilution |

The net error is **not a constant factor** and therefore does not cancel in a comparison: a slow
implementation makes Zrk work less, which raises that implementation's apparent CPU share. The
estimate is biased in favour of slow implementations.

### 1.2 Specific defects found

**RAPL discovery (`sysmetrics/rapl.go`)**

1. Only `intel-rapl:N` was globbed; `intel-rapl-mmio:N` was ignored entirely. Harmless by accident,
   but the code had no concept of "the same package through a second control type".
2. **`psys` was treated as a package.** The filter was purely structural (`strings.Count(base, ":") != 1`),
   so a top-level `psys` domain — which on many client parts *contains* the package domains — was
   summed **with** them. On such a machine every reported joule was roughly doubled.
3. **A missing wrap point silently produced zero.** `max, _ := readUint(...)` discarded the error, and
   `Joules` only handled a wrap `else if r.max[i] > 0`. A wrapped counter with `max == 0` contributed
   **0 J** for that package, silently. On a typical Intel part `max_energy_range_uj ≈ 262 kJ`, so a
   package drawing 100 W wraps every ~44 minutes.
4. **`Joules` silently dropped packages** on a length mismatch (`break`), and `Read` returning an error
   made the sampler skip the sample entirely (`sampler.go:113`). The gap was then crossed by linear
   interpolation of a cumulative series (`series.at`), inventing joules that were never measured.
5. No per-domain preservation, no timestamps, no duration, no way to tell "the counter did not move"
   from "nothing happened".

**Idle baseline (`runner.go:592-610`, called at `runner.go:668`)**

6. **One 6-second window, taken once**, during the audit, *before* phase A. Stored on
   `AuditResult.IdlePower` and subtracted from every round of every endpoint and every load level
   afterwards — often tens of minutes later, at a different thermal and turbo state.
7. **No stability check at all.** Any single reading was accepted.
8. **Carried-over results reused a baseline from a previous run** (`phaseA`: `if !s.ir.Reused { r.audit(...) }`).

**Window timing**

9. The energy window was cut from the *client's* reported duration (`dur` from `res.DurationUS`) and the
   cumulative joule series was **interpolated** at both edges. Interpolating a counter is not a
   measurement; and nothing checked that the samples actually covered the window.

**cgroup accounting (`sysmetrics/docker.go`)**

10. Only `cpu_usage.total_usage` and memory came from the Docker stats API. **Throttling was never
    read.** A CPU-quota-throttled SUT produced a *lower* energy-per-request and looked more efficient.
11. The README claimed "cgroup v2 statistics"; the code used the Docker API's aggregate and never
    touched `cpu.stat`.

**ORM path (`orm.go:168`)**

12. Correct in scope (`withDB: true`, controller outside the window), but the package energy was still
    whole-host, and the engine's own control-plane CPU was in the `hostBusySeconds` denominator.

**`energycheck`**

13. Tested only the *internal consistency of the model* (shares sum to ≤ 1) using synthetic burners. By
    construction it could never detect that CPU-time share is the wrong key for energy.

**Schema, fingerprint, dashboard**

14. Nothing recorded whether the load generator shared the host — because it always did.
15. `settingsSignature` contained no energy-specific input.
16. The dashboard labelled the CPU-share estimate plainly **"Energy per request"** and made it the sole
    input of the landing page's efficiency ranking (`main.go:171`). An estimate was presented, and
    ranked, as a measurement.

---

## 2. What was implemented

### 2.1 Isolated load generator (primary architecture)

```
  Machine A (orchestrator + load)            Machine B (device under test)
  ───────────────────────────────            ──────────────────────────────
  benchd run                                 benchd agent      :8100
    Zrk v3.0.5  ──── HTTP ───────────────▶   framework container  :8080/:9100
    control plane ── Docker (DOCKER_HOST) ▶  (built and started here)
    SQL audit ────── PostgreSQL ──────────▶  postgres             :5432
    sampler ──────── agent HTTP ──────────▶  RAPL · /proc/stat · cgroup v2
```

**Zrk v3.0.5 was inspected, not assumed** (`github.com/zoxy-io/zrk`, `src/cli.zig`). It is a pure local
CLI that takes a target URL; it has no agent, daemon or remote mode. So the only correct integration is
the one above: Zrk stays on machine A and points at machine B. No Zrk API was invented and no Zrk
semantics changed — the invocation is byte-for-byte the same, only the URL differs.

**Explicit behaviour**

| step | behaviour |
|---|---|
| start | the orchestrator fetches `GET /v1/host` once and **refuses** an agent whose protocol version or energy methodology differs from its own |
| SUT lifecycle | containers are built and run on B via `DOCKER_HOST`; the runner publishes `8080`/`9100` on `BENCH_SUT_PUBLISH_BIND` and targets `BENCH_SUT_HOST` |
| timing | durations come from **B's own monotonic clock** (`Sample.MonoNS`), so neither clock skew between the machines nor A's scheduling can distort a window |
| sampling | 4 Hz `GET /v1/sample?sut=…&db=…`; the sampler takes an explicit reading immediately before and after the load so the window is **enclosed by readings that exist** |
| completion | the load ends when the Zrk process exits; one final reading is taken through an uncancelled context |
| transfer | all readings are JSON over HTTP with bearer auth; the agent is read-only and does no load generation, no building and no benchmark logic |
| failure | an unreachable agent logs an error, energy becomes `unavailable`, and the performance benchmark proceeds unchanged |

Single-machine operation is fully preserved and marked `shared_host_estimate`.

### 2.2 Primary measurement

`DUT CPU package energy` — the sum of the `package-N` RAPL counters of machine B.

* every physical package read and summed **exactly once**; multi-socket supported
* sub-domains (`core`/`uncore`/`dram`) read, preserved per domain, **never** added to their parent
* `psys` read and reported as `platform_energy_j`, **never** summed with the packages
* `intel-rapl-mmio:N` duplicating a package is detected by name and marked `duplicate`
* wrap-around reconstructed per domain from `max_energy_range_uj`; a package whose wrap point is
  unknown is **refused at open** with a reason rather than silently reading 0 J across a wrap
* a package that becomes unreadable mid-run is a hard error, never a dropped term
* every reading carries a wall timestamp and a monotonic offset; the delta carries its own duration
* it is never multiplied by a CPU share, and never described as per-process energy

### 2.3 Paired idle baseline

Measured **around every workload**, never once per run:

```
start SUT + dependencies → warm up → N idle windows → WORKLOAD → N idle windows
idle_power_w = mean(before, after)
```

Rejected, with a reason, when: fewer than `idle_windows` on either side; spread > `idle_max_spread`
(10 %); drift between the two sides > `idle_max_drift` (7 %); the machine is not idle (> 0.5 busy
cores); or any window has no energy or no duration. **Never replaced by zero.** Services stay running
throughout. Defaults 2 × 8 s per side; measured outside the window, so performance is unaffected.

### 2.4 Metrics

Raw and derived are kept apart, and every metric carries its `kind` and `quality`:

```
package_energy_j, package_power_w, per_domain_j        measurement
idle_power_before_w, idle_power_after_w                measurement
idle_energy_j = idle_power_w × window_seconds          derived
dynamic_package_energy_j = package_energy_j − idle_energy_j     derived
energy_per_success_j = dynamic_package_energy_j / successes     derived
energy_per_1m_success_j = energy_per_success_j × 1e6            derived
wall_energy_j, wall_power_w   (external meter only)    measurement
attributed_*                  (pre-v3 CPU share)       estimate, deprecated
```

### 2.5 Measurement quality

`isolated_dut_hardware` · `shared_host_estimate` · `unavailable`. Decided by **topology and validity,
not by how the numbers look**. Carried on every metric, every aggregate, every level, the environment
and the published bundle. `compare.gateEnergyQuality` keeps a ranking at a single quality and excludes
the rest with a reason; the environment signature includes the topology, so a partial run cannot pool
across modes either.

### 2.6 Validity

Eleven checks per window: native Linux, RAPL readability, cgroup v2, isolation, baseline stability,
successful requests, error rate, load-generator saturation, SUT throttling, window alignment (≤ 5 %
skew between the energy samples and the load generator's window), DUT background activity. A
load-generator-limited level has its efficiency aggregates withheld with the reason.

### 2.7 cgroup v2

`cpu.stat` (`usage_usec`, `user_usec`, `system_usec`, `nr_periods`, `nr_throttled`, `throttled_usec`),
`memory.current`, `memory.stat`, `cgroup.procs` — for the SUT and, in the ORM suite, PostgreSQL;
descendants included by construction. Reported as **diagnostics** next to the hardware energy, never as
energy. ORM scope unchanged: ORM + PostgreSQL in, controller out.

### 2.8 External power meter

Optional, independent, separate from RAPL (`BENCH_POWER_METER_URL`). Whole-server energy is reported
**only** when a meter actually supplied readings; a cumulative counter is preferred over integrating
sampled power and the result says which was used. Never derived from CPU counters.

---

## 3. Remaining limitations

1. **The idle baseline is a model.** It assumes the machine's idle draw during the workload equals the
   mean of the windows before and after. This is the weakest remaining assumption in the derived
   metrics — which is why the raw counters are always published beside them and the gate is strict.
2. **Package ≠ server.** Even an isolated measurement covers the CPU packages (plus `dram` where the
   domain exists). Disks, NICs, fans and PSU losses need the external meter.
3. **Port publishing weakens the sandbox.** In the isolated topology the SUT's ports must be published
   on machine B, so its `benchnet` is not `internal`. The "benchmarked code has no network" guarantee
   becomes "no network if the DUT has none". Firewall the DUT or stay single-machine.
4. **Energy costs wall-clock time**: ~32 s of idle measurement per measured round at the defaults.
5. **`benchd agent` needs root** on the DUT (counters are root-only since Linux 5.10).
6. **No absolute calibration was performed here** — no RAPL hardware and no AC meter exist in this
   environment. The calibration procedure is documented in the README; synthetic CPU load cannot
   establish absolute accuracy and `energycheck` says so in its own output.
7. **`DOCKER_HOST=ssh://` was not exercised end-to-end** (no second machine available). The agent,
   the remote client, the sampler and the quality classification were exercised against a real agent
   over a real HTTP server; the remote-Docker leg rests on Docker's documented behaviour.
8. The legacy `attributed_*` estimate is retained and still computed; it is labelled deprecated
   everywhere, but it is still published, so a consumer that ignores labels can still misread it.
