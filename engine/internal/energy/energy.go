// Package energy holds the platform's energy measurement methodology: what is measured, what is
// derived from it, when a measurement may be trusted, and how honest the result is about its own
// provenance. It is deliberately pure (no I/O, no clocks) so every rule below is unit-testable.
//
// # What is measured
//
// The primary quantity is DUT CPU PACKAGE ENERGY: the sum of the RAPL `package-N` counters of the
// machine running the system under test, over the measured window. It covers everything that
// executes on those packages - the framework, the kernel's network and interrupt processing, and
// colocated dependencies such as PostgreSQL. It is a hardware counter, not a model.
//
// It is explicitly NOT:
//
//   - per-process energy. RAPL has no notion of a PID.
//   - whole-server energy. Disks, fans, NICs, PSU losses and non-CPU memory rails are outside the
//     package domains. Whole-server figures are only reported when an external AC meter supplies them.
//
// # What is derived
//
//	idle_energy_j            = idle_power_w x window_seconds
//	dynamic_package_energy_j = package_energy_j - idle_energy_j
//	energy_per_success_j     = dynamic_package_energy_j / successful_requests
//
// idle_power_w comes from PAIRED idle windows measured immediately before and immediately after the
// workload, with the SUT and its dependencies up and warm. A single baseline taken minutes earlier
// cannot track thermal drift, turbo residency or a changed background load, so it is not used.
//
// # Measurement quality
//
// A number produced while the load generator shares the CPU packages with the SUT measures both.
// Such a result is marked `shared_host_estimate` and must never be ranked against an
// `isolated_dut_hardware` result. See Quality.
package energy

import (
	"fmt"
	"math"
	"sort"
)

// MethodologyVersion identifies this measurement methodology. It is part of the result fingerprint:
// bumping it invalidates every cached measurement taken with an older methodology.
//
//	1  (implicit) RAPL package energy minus a single 6 s idle baseline, times the SUT's share of
//	   host busy CPU time. An estimate presented as a measurement.
//	2  (implicit) unchanged methodology, p90 persistence only.
//	3  DUT CPU package energy as the primary quantity, paired before/after idle baselines with a
//	   stability gate, explicit raw/derived separation, explicit measurement quality, isolated
//	   load generator support and optional external AC metering.
const MethodologyVersion = 3

// Name is the methodology identifier recorded with every result.
var Name = fmt.Sprintf("breeze-energy/%d", MethodologyVersion)

// Quality says how much a given energy result can be trusted. It is never inferred from a number;
// it is decided by the topology the measurement actually ran in.
type Quality string

const (
	// QualityIsolatedDUT means the load generator ran on a different physical machine, the DUT's own
	// RAPL counters were read by the agent on that machine, and every validity check passed.
	QualityIsolatedDUT Quality = "isolated_dut_hardware"
	// QualitySharedHost means the load generator and the SUT shared the CPU packages being measured.
	// The package counters include the load generator; anything per-implementation is an ESTIMATE.
	QualitySharedHost Quality = "shared_host_estimate"
	// QualityUnavailable means no energy figure may be reported at all.
	QualityUnavailable Quality = "unavailable"
)

// Comparable reports whether two results may appear in the same ranking.
func Comparable(a, b Quality) bool { return a == b && a != QualityUnavailable }

// Trusted reports whether q is a hardware measurement of an isolated DUT.
func (q Quality) Trusted() bool { return q == QualityIsolatedDUT }

// Label is the short human-readable form shown next to a number.
func (q Quality) Label() string {
	switch q {
	case QualityIsolatedDUT:
		return "isolated DUT, hardware counters"
	case QualitySharedHost:
		return "shared host, estimate only"
	default:
		return "unavailable"
	}
}

// ---------------------------------------------------------------- idle baseline

// IdleWindow is one measured idle interval: the SUT and its dependencies are running and warm, but
// no benchmark load is offered.
type IdleWindow struct {
	Seconds  float64 `json:"seconds"`
	PackageJ float64 `json:"package_energy_j"`
	HostBusy float64 `json:"host_busy_cpu_seconds"` // CPU seconds the whole DUT spent working
	When     string  `json:"when"`                  // "before" or "after"
}

// PowerW is the average package power over the window.
func (w IdleWindow) PowerW() float64 {
	if w.Seconds <= 0 {
		return 0
	}
	return w.PackageJ / w.Seconds
}

// Baseline is the idle power estimated from the windows measured around one workload.
type Baseline struct {
	Before        []IdleWindow `json:"before"`
	After         []IdleWindow `json:"after"`
	PowerBeforeW  float64      `json:"idle_power_before_w"`
	PowerAfterW   float64      `json:"idle_power_after_w"`
	PowerW        float64      `json:"idle_power_w"` // the figure actually subtracted
	SpreadRatio   float64      `json:"spread_ratio"` // (max-min)/mean over every window
	DriftRatio    float64      `json:"drift_ratio"`  // |after-before| / mean
	HostBusyCores float64      `json:"idle_host_busy_cores"`
	Stable        bool         `json:"stable"`
	Reason        string       `json:"reason,omitempty"`
}

// BaselinePolicy are the limits a paired baseline must satisfy.
type BaselinePolicy struct {
	MinWindowsPerSide int     // idle windows required before AND after the workload
	MaxSpreadRatio    float64 // (max-min)/mean across all windows
	MaxDriftRatio     float64 // |after-before|/mean
	MaxHostBusyCores  float64 // background CPU activity tolerated while "idle"
}

// DefaultPolicy is the policy used when a run does not override it.
func DefaultPolicy() BaselinePolicy {
	return BaselinePolicy{MinWindowsPerSide: 2, MaxSpreadRatio: 0.10, MaxDriftRatio: 0.07, MaxHostBusyCores: 0.5}
}

func meanOf(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

// EstimateBaseline combines the idle windows measured before and after a workload into the idle
// power that will be subtracted, and decides whether that estimate is stable enough to use.
//
// An unstable or missing baseline is NEVER silently replaced by zero: Stable is false, Reason says
// why, and the caller must report the energy result as unavailable.
func EstimateBaseline(before, after []IdleWindow, p BaselinePolicy) Baseline {
	if p.MinWindowsPerSide <= 0 {
		p = DefaultPolicy()
	}
	b := Baseline{Before: before, After: after}
	var all, beforeW, afterW, busy []float64
	for _, w := range before {
		if w.Seconds <= 0 || w.PackageJ <= 0 {
			b.Reason = "an idle window before the workload has no energy or no duration"
			return b
		}
		beforeW = append(beforeW, w.PowerW())
		all = append(all, w.PowerW())
		busy = append(busy, w.HostBusy/w.Seconds)
	}
	for _, w := range after {
		if w.Seconds <= 0 || w.PackageJ <= 0 {
			b.Reason = "an idle window after the workload has no energy or no duration"
			return b
		}
		afterW = append(afterW, w.PowerW())
		all = append(all, w.PowerW())
		busy = append(busy, w.HostBusy/w.Seconds)
	}
	if len(before) < p.MinWindowsPerSide || len(after) < p.MinWindowsPerSide {
		b.Reason = fmt.Sprintf("paired idle baseline needs at least %d window(s) before and after the workload, got %d and %d",
			p.MinWindowsPerSide, len(before), len(after))
		return b
	}
	b.PowerBeforeW, b.PowerAfterW = meanOf(beforeW), meanOf(afterW)
	b.HostBusyCores = meanOf(busy)
	// The subtracted figure is the mean of the two sides: it is the best single estimate of the idle
	// draw *during* the workload, and it is symmetric, so a slow warm-up cannot bias it in one direction.
	b.PowerW = (b.PowerBeforeW + b.PowerAfterW) / 2
	if b.PowerW <= 0 {
		b.Reason = "idle power estimated as zero or negative"
		return b
	}
	sorted := append([]float64(nil), all...)
	sort.Float64s(sorted)
	mean := meanOf(all)
	b.SpreadRatio = (sorted[len(sorted)-1] - sorted[0]) / mean
	b.DriftRatio = math.Abs(b.PowerAfterW-b.PowerBeforeW) / mean
	switch {
	case b.SpreadRatio > p.MaxSpreadRatio:
		b.Reason = fmt.Sprintf("idle power is not steady: %.1f%% spread over %d window(s) (limit %.1f%%); "+
			"something else on the DUT is drawing power", 100*b.SpreadRatio, len(all), 100*p.MaxSpreadRatio)
	case b.DriftRatio > p.MaxDriftRatio:
		b.Reason = fmt.Sprintf("idle power drifted %.1f%% between before (%.1f W) and after (%.1f W) the workload "+
			"(limit %.1f%%); the machine had not settled", 100*b.DriftRatio, b.PowerBeforeW, b.PowerAfterW, 100*p.MaxDriftRatio)
	case p.MaxHostBusyCores > 0 && b.HostBusyCores > p.MaxHostBusyCores:
		b.Reason = fmt.Sprintf("the DUT is not idle between runs: %.2f busy CPU core(s) during the baseline windows (limit %.2f)",
			b.HostBusyCores, p.MaxHostBusyCores)
	default:
		b.Stable = true
	}
	return b
}

// ---------------------------------------------------------------- derived metrics

// Window is the measured workload interval.
type Window struct {
	Seconds    float64            `json:"seconds"`
	PackageJ   float64            `json:"package_energy_j"`
	PerDomainJ map[string]float64 `json:"per_domain_j,omitempty"`
	Packages   int                `json:"packages"`
	Successes  int64              `json:"successful_requests"`
}

// Metrics are the energy figures of one measured window. Raw counter output and figures derived
// from it are kept apart on purpose: PackageEnergyJ is what the hardware reported, everything
// below IdleEnergyJ depends on the baseline model.
type Metrics struct {
	// raw
	PackageEnergyJ float64            `json:"package_energy_j"`
	PackagePowerW  float64            `json:"package_power_w"`
	PerDomainJ     map[string]float64 `json:"per_domain_j,omitempty"`
	Packages       int                `json:"packages"`
	DurationSec    float64            `json:"measurement_duration_seconds"`
	Successes      int64              `json:"successful_requests"`
	// derived
	IdlePowerBeforeW    float64 `json:"idle_power_before_w"`
	IdlePowerAfterW     float64 `json:"idle_power_after_w"`
	IdlePowerW          float64 `json:"idle_power_w"`
	IdleEnergyJ         float64 `json:"idle_energy_j"`
	DynamicPackageJ     float64 `json:"dynamic_package_energy_j"`
	DynamicPackagePowerW float64 `json:"dynamic_package_power_w"`
	EnergyPerSuccessJ   float64 `json:"energy_per_success_j"`
	EnergyPer1MSuccessJ float64 `json:"energy_per_1m_success_j"`

	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// Compute derives the energy metrics of one window from the raw package energy and a paired baseline.
// It returns Available=false with a reason whenever the inputs cannot support a figure; it never
// substitutes zero for a missing baseline and never clamps a negative dynamic energy to zero.
func Compute(w Window, b Baseline) Metrics {
	m := Metrics{PackageEnergyJ: w.PackageJ, PerDomainJ: w.PerDomainJ, Packages: w.Packages,
		DurationSec: w.Seconds, Successes: w.Successes,
		IdlePowerBeforeW: b.PowerBeforeW, IdlePowerAfterW: b.PowerAfterW, IdlePowerW: b.PowerW}
	switch {
	case w.Seconds <= 0:
		m.Reason = "the measurement window has no duration"
		return m
	case w.PackageJ <= 0:
		m.Reason = "the RAPL package counters did not advance during the window"
		return m
	}
	m.PackagePowerW = w.PackageJ / w.Seconds
	if !b.Stable {
		m.Reason = "no usable idle baseline: " + b.Reason
		return m
	}
	m.IdleEnergyJ = b.PowerW * w.Seconds
	m.DynamicPackageJ = w.PackageJ - m.IdleEnergyJ
	m.DynamicPackagePowerW = m.DynamicPackageJ / w.Seconds
	if m.DynamicPackageJ <= 0 {
		m.Reason = fmt.Sprintf("the window used no more energy than the idle baseline (%.1f J measured, %.1f J idle): "+
			"the offered load is too light to measure", w.PackageJ, m.IdleEnergyJ)
		return m
	}
	if w.Successes <= 0 {
		m.Reason = "no successful requests: energy per request is undefined"
		return m
	}
	m.EnergyPerSuccessJ = m.DynamicPackageJ / float64(w.Successes)
	m.EnergyPer1MSuccessJ = m.EnergyPerSuccessJ * 1e6
	m.Available = true
	return m
}
