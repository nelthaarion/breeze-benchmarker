package runner

// Partial mode: re-measure only what changed.
//
// A stored result may stand in for a fresh measurement only if everything that can influence the
// numbers is identical. That is captured in a fingerprint (see fingerprint) and checked in
// reusable. Two more rules keep the comparison honest:
//
//   - Reuse works per ENDPOINT. When the fingerprint matches, every endpoint that was measured completely is
//     kept and only the missing or unfinished ones are measured; the audits are not repeated.
//   - Only deterministic findings are carried over. An endpoint that was excluded by a measurement
//     problem (Zrk failure, error rate, probe failures under load) is measured again, so a transient
//     failure never becomes permanent.
//   - Fixed-rate levels are only valid at the offered load they were measured at. Every
//     implementation of a suite is compared at the same req/s, derived from the slowest valid
//     implementation. When a new or changed implementation moves that reference, the fixed-rate
//     levels of the carried-over results are measured again (the audit and the capacity numbers are
//     kept). See ratesMatch.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"benchplatform/internal/config"
	"benchplatform/internal/energy"
	"benchplatform/internal/model"
	"benchplatform/internal/spec"
)

// The method version identifies the measurement and audit logic. A stored result is only as good as the code that
// produced it, so changes that can alter a result (audit rules, how windows are cut, energy attribution, how
// the capacity ceiling is chosen) bump it, and every stored result is measured again instead of being
// carried over with a verdict that a fixed bug had produced. It is kept per suite: a change that cannot alter
// the results of a suite must not make them obsolete (hours of benchmarking for nothing).
//
//	Frameworks 5  replaced rate-capped capacity probing with Zrk --closed capacity runs, fixed-rate -R latency
//	             measurements, explicit unsampled warm-up, native JSON/Hdr parsing and Zrk loadgen diagnostics.
//	ORMs 6        same measurement replacement plus the SQL audit window semantics from method version 5.
//
// Frameworks 6 / ORMs 7: persist native p90 alongside p50/p99 for every measured round.
// Invalidate old fingerprints so partial mode cannot retain results without p90.
//
// Frameworks 7 / ORMs 9 (energy methodology 3): the energy measurement was redesigned. The primary
// quantity is the DUT's CPU package energy read from hardware counters, every window gets its own
// paired before/after idle baseline with a stability gate, the measurement quality and topology are
// recorded, and the old CPU-time-share attribution is demoted to a labelled estimate. Results taken
// with the previous methodology cannot be mixed with these, so every stored fingerprint is invalidated.
const (
	frameworkMethodVersion = 7
	ormMethodVersion       = 9
)

// methodVersionOf is the method version of a suite's results.
func methodVersionOf(kind string) int {
	if kind == config.KindORM {
		return ormMethodVersion
	}
	return frameworkMethodVersion
}

// settingsSignature covers the run settings that change how a single measurement is taken. The seed,
// the shuffle order, the endpoint/connection selection and the mode are deliberately absent: they decide
// what is measured, not what a measurement is. (Coverage of endpoints and connections is checked
// separately in reusable.)
func settingsSignature(cfg model.RunConfig, sqlMode, kind string) string {
	h := sha256.New()
	cooldown, probe := 0, 0
	threads := cfg.Threads
	if kind == config.KindORM {
		threads = 0
	}
	if cfg.CooldownSec != nil {
		cooldown = *cfg.CooldownSec
	}
	if cfg.ProbeRate != nil {
		probe = *cfg.ProbeRate
	}
	fmt.Fprintf(h, "threads=%d|duration=%d|rounds=%d|capacity_rounds=%d|levels=%v|cooldown=%d|zrk_warmup=%d|payload=%d|max_err=%g|probe=%d|audit=%d",
		threads, cfg.DurationSec, cfg.Rounds, cfg.CapacityRounds, cfg.LoadLevels, cooldown, warmupSec,
		cfg.PayloadValues, cfg.MaxErrorRate, probe, cfg.AuditCases)
	// Energy settings change what an energy number means (how long the window is, how many
	// repetitions average out the noise, how the idle baseline is established and how strict its
	// stability gate is), so a stored result taken under other settings must not be reused.
	fmt.Fprintf(h, "|energy_method=%s|energy_duration=%d|energy_rounds=%d|idle_windows=%d|idle_window=%d|idle_spread=%g|idle_drift=%g",
		energy.Name, cfg.EnergyDuration(), cfg.EnergyRoundCount(), cfg.IdleWindows, cfg.IdleWindowSec,
		cfg.IdleMaxSpread, cfg.IdleMaxDrift)
	if kind == config.KindORM {
		fmt.Fprintf(h, "|sql=%s|driver=orm-direct-v1|concurrency=%d", sqlMode, cfg.ConnectionsFor(kind)[0])
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// fingerprint joins the parts that identify a measurement into one digest.
func fingerprint(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// findEndpoint returns the stored result of one endpoint at one connection count.
func findEndpoint(ir *model.IntegrationResult, endpoint string, conns int) *model.EndpointResult {
	if ir == nil {
		return nil
	}
	for _, er := range ir.Endpoints {
		if er != nil && er.Endpoint == endpoint && er.Connections == conns {
			return er
		}
	}
	return nil
}

// fixedLevel returns the constant-rate level measured at the given fraction of the reference.
func fixedLevel(er *model.EndpointResult, fraction float64) *model.LevelResult {
	for _, l := range er.Levels {
		if l != nil && l.Kind == "fixed" && math.Abs(l.Fraction-fraction) < 1e-9 {
			return l
		}
	}
	return nil
}

// deterministicInvalid reports whether an endpoint was excluded because of what the code *is* (the
// audit before any load), as opposed to something that happened during a measurement.
func deterministicInvalid(reason string) bool {
	for _, p := range []string{"serves routes outside the contract", "conformance failed", "SQL audit failed"} {
		if strings.HasPrefix(reason, p) {
			return true
		}
	}
	return false
}

// settled reports whether a stored endpoint result is complete and final.
func settled(er *model.EndpointResult, levels []float64) bool {
	if er == nil {
		return false
	}
	if !er.Valid {
		return deterministicInvalid(er.InvalidReason)
	}
	capacity := false
	for _, level := range er.Levels {
		if level != nil && level.Kind == "capacity" {
			capacity = true
			break
		}
	}
	if !capacity {
		return false
	}
	for _, f := range levels {
		if fixedLevel(er, f) == nil {
			return false
		}
	}
	return true
}

// reusable decides whether prev (the stored result of the same implementation) can stand in for a fresh
// measurement: the fingerprint must match and the implementation must have been audited successfully.
// Which endpoints are actually kept is decided by reuseOf.
func reusable(cfg model.RunConfig, impl *config.Implementation, fresh, prev *model.IntegrationResult) bool {
	if cfg.Mode != model.ModePartial || prev == nil || fresh == nil {
		return false
	}
	return prev.Status == "ok" && prev.Audit != nil && fresh.Fingerprint != "" && prev.Fingerprint == fresh.Fingerprint
}

// missingCount is how many (endpoint, connection count) combinations this run asks for that the
// implementation has no stored result for yet.
func missingCount(ir *model.IntegrationResult, cfg model.RunConfig, impl *config.Implementation) int {
	n := 0
	for _, ep := range spec.BySuite(impl.Kind, cfg.Endpoints) {
		for _, conns := range cfg.ConnectionsFor(impl.Kind) {
			if findEndpoint(ir, ep.ID, conns) == nil {
				n++
			}
		}
	}
	return n
}

// clone deep-copies a result through JSON (nil if it cannot be copied, which means "do not reuse").
func clone(ir *model.IntegrationResult) *model.IntegrationResult {
	data, err := json.Marshal(ir)
	if err != nil {
		return nil
	}
	var out model.IntegrationResult
	if err := json.Unmarshal(data, &out); err != nil {
		return nil
	}
	return &out
}

func containsInt(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// reuseOf returns the copy of prev that goes into this run: the same numbers and provenance (source
// hash, image, when and in which run they were measured), restricted to the endpoints and connection
// counts this run asks for, and flagged as carried over. Endpoints that were not measured completely
// (for example because Zrk failed) are dropped here so they are measured again.
func reuseOf(prev *model.IntegrationResult, cfg model.RunConfig) *model.IntegrationResult {
	ru := clone(prev)
	if ru == nil {
		return nil
	}
	kept := []*model.EndpointResult{}
	for _, er := range ru.Endpoints {
		if len(cfg.Endpoints) > 0 && !contains(cfg.Endpoints, er.Endpoint) {
			continue
		}
		if !containsInt(cfg.ConnectionsFor(prev.Kind), er.Connections) || !settled(er, cfg.LoadLevels) {
			continue
		}
		kept = append(kept, er)
	}
	ru.Endpoints = kept
	ru.Reused = true
	return ru
}

// targetRate is the constant request rate of a load level: the fraction of the reference capacity.
func targetRate(fraction, ref float64) int {
	return max(int(math.Round(fraction*ref)), 1)
}

// ratesMatch reports whether every fixed-rate level of er was measured at exactly the offered load the
// current reference asks for.
func ratesMatch(er *model.EndpointResult, ref float64, levels []float64) bool {
	if ref <= 0 {
		return false
	}
	for _, f := range levels {
		l := fixedLevel(er, f)
		if l == nil || l.TargetRPS != float64(targetRate(f, ref)) {
			return false
		}
	}
	return true
}

// needsPhaseB reports whether a carried-over implementation has any endpoint whose fixed-rate levels
// were measured at another offered load than the current reference.
func needsPhaseB(cfg model.RunConfig, ir *model.IntegrationResult, refs map[string]float64) bool {
	for _, er := range ir.Endpoints {
		if !er.Valid {
			continue
		}
		if !ratesMatch(er, refs[refKey(er)], cfg.LoadLevels) {
			return true
		}
	}
	return false
}

func refKey(er *model.EndpointResult) string {
	return fmt.Sprintf("%s|%d", er.Endpoint, er.Connections)
}

// capacityOnly drops the fixed-rate levels (measured at a stale offered load) and keeps the capacity run.
func capacityOnly(levels []*model.LevelResult) []*model.LevelResult {
	if len(levels) > 0 && levels[0].Kind == "capacity" {
		return levels[:1]
	}
	return levels
}
