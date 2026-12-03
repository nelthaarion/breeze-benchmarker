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
//   - The rate-ramp scenario is fixed by the run config. A carried-over result is reusable only
//     when its ramp start/end match exactly; capacity remains independent of the ramp.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
// Frameworks 7 / ORMs 9: energy methodology 3.
// Frameworks 10 / ORMs 12: one linear rate-ramp invocation per connection/concurrency and round;
// native ZRK HdrHistograms are persisted and merged across rounds for pooled latency percentiles.
// ORM direct drivers use the same offered-rate schedule and a mergeable native histogram; Zrk is
// never used for ORM operations.
//
// Frameworks 11: two new contract endpoints, cached-plaintext and cached-query, with their own audits
// (the unknown-route allowance set grew) and a pool-based load script. Every implementation's source
// changed with the new routes, so all framework results are re-measured rather than carried over.
// ORMs 13: the direct drivers resolve a latency quantile at rank round(p*n) like HdrHistogram instead
// of ceil(p*n), so a pooled ORM percentile means the same thing as a framework one. Stored ORM
// percentiles were produced with the old rule and are measured again.
const (
	frameworkMethodVersion = 11
	ormMethodVersion       = 13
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
	fmt.Fprintf(h, "threads=%d|duration=%d|rounds=%d|capacity_rounds=%d|ramp_start=%d|ramp_end=%d|cooldown=%d|warmup=%d|payload=%d|max_err=%g|probe=%d|audit=%d",
		threads, cfg.DurationSec, cfg.Rounds, cfg.CapacityRounds, cfg.RateRampStart, cfg.RateRampEnd, cooldown, warmupSec,
		cfg.PayloadValues, cfg.MaxErrorRate, probe, cfg.AuditCases)
	// Energy settings change what an energy number means (how long the window is, how many
	// repetitions average out the noise, how the idle baseline is established and how strict its
	// stability gate is), so a stored result taken under other settings must not be reused.
	fmt.Fprintf(h, "|energy_method=%s|energy_duration=%d|energy_rounds=%d|idle_windows=%d|idle_window=%d|idle_spread=%g|idle_drift=%g",
		energy.Name, cfg.EnergyDuration(), cfg.EnergyRoundCount(), cfg.IdleWindows, cfg.IdleWindowSec,
		cfg.IdleMaxSpread, cfg.IdleMaxDrift)
	if kind == config.KindORM {
		fmt.Fprintf(h, "|sql=%s|driver=orm-direct-v3|concurrency=%d", sqlMode, cfg.ConnectionsFor(kind)[0])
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

// rampLevel returns the complete configured ramp for the endpoint.
func rampLevel(er *model.EndpointResult, start, end int) *model.LevelResult {
	if er == nil {
		return nil
	}
	for _, level := range er.Levels {
		if level != nil && level.Kind == "ramp" && level.RateRampStart == start && level.RateRampEnd == end {
			return level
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
func settled(er *model.EndpointResult, rateStart, rateEnd, requiredRounds int) bool {
	if er == nil {
		return false
	}
	if !er.Valid {
		return deterministicInvalid(er.InvalidReason)
	}
	capacity := false
	for _, level := range er.Levels {
		// A capacity level with no rounds is a failed/empty measurement, not a reusable result.
		if level != nil && level.Kind == "capacity" && (len(level.Rounds) > 0 || level.Aggregate[model.MThroughput].Summary != nil) {
			capacity = true
			break
		}
	}
	if !capacity {
		return false
	}
	return rampMatches(er, rateStart, rateEnd, requiredRounds)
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

// rampRoundsOf is how many rate-ramp rounds a run with these settings actually takes: the energy
// repetition count when energy is being measured, the ordinary round count otherwise. Reuse and
// planning must compare against this number, not cfg.Rounds: otherwise a complete energy ramp is
// measured again (energy_rounds > rounds) or a ramp that is short by the energy repetitions is
// accepted as complete (energy_rounds < rounds).
func rampRoundsOf(cfg model.RunConfig, energyAvailable bool) int {
	if energyAvailable {
		return cfg.EnergyRoundCount()
	}
	return cfg.Rounds
}

// reuseOf returns the copy of prev that goes into this run: the same numbers and provenance (source
// hash, image, when and in which run they were measured), restricted to the endpoints and connection
// counts this run asks for, and flagged as carried over. Endpoints that were not measured completely
// (for example because Zrk failed) are dropped here so they are measured again.
func reuseOf(prev *model.IntegrationResult, cfg model.RunConfig, requiredRounds int) *model.IntegrationResult {
	ru := clone(prev)
	if ru == nil {
		return nil
	}
	kept := []*model.EndpointResult{}
	for _, er := range ru.Endpoints {
		// A stored endpoint that the current contract no longer defines (for example a route that
		// was removed) must never be carried over or measured again: it has no request generator
		// and no audit, and keeping it would publish a result for a route that no longer exists.
		if !spec.ValidID(er.Endpoint) {
			continue
		}
		if len(cfg.Endpoints) > 0 && !contains(cfg.Endpoints, er.Endpoint) {
			continue
		}
		if !containsInt(cfg.ConnectionsFor(prev.Kind), er.Connections) || !settled(er, cfg.RateRampStart, cfg.RateRampEnd, requiredRounds) {
			continue
		}
		kept = append(kept, er)
	}
	ru.Endpoints = kept
	ru.Reused = true
	return ru
}

// rampMatches reports whether a carried endpoint already has the configured full rate ramp.
func rampMatches(er *model.EndpointResult, rateStart, rateEnd, requiredRounds int) bool {
	level := rampLevel(er, rateStart, rateEnd)
	return level != nil && requiredRounds > 0 && len(level.Rounds) >= requiredRounds
}

// needsPhaseB reports whether a carried implementation has any endpoint that lacks the configured ramp.
func needsPhaseB(cfg model.RunConfig, ir *model.IntegrationResult, _ map[string]float64, requiredRounds int) bool {
	if ir == nil {
		return false
	}
	for _, er := range ir.Endpoints {
		if er != nil && er.Valid && !rampMatches(er, cfg.RateRampStart, cfg.RateRampEnd, requiredRounds) {
			return true
		}
	}
	return false
}

func refKey(er *model.EndpointResult) string {
	return fmt.Sprintf("%s|%d", er.Endpoint, er.Connections)
}

// capacityOnly drops the previous ramp and keeps the independent capacity run.
func capacityOnly(levels []*model.LevelResult) []*model.LevelResult {
	if len(levels) > 0 && levels[0].Kind == "capacity" {
		return levels[:1]
	}
	return levels
}

// InheritSettings copies the measurement settings of the stored snapshot into cfg. The selection
// (mode, suites, implementations, languages, endpoints) is deliberately left alone: it says WHAT to
// measure, while the inherited settings say HOW, and two results are only comparable when the "how"
// is identical.
//
// Without this, a single-implementation run with a different -threads / -duration / -rounds would
// change the settings signature, every stored implementation would become incompatible, and
// publishing the filtered run would silently drop all of them from the dataset. With it, a filtered
// run can only replace the measurements it actually took.
func (r *Runner) InheritSettings(cfg model.RunConfig) (model.RunConfig, error) {
	if r.St == nil {
		return cfg, nil
	}
	snap, err := r.St.LoadSnapshot()
	if err != nil {
		return cfg, fmt.Errorf("cannot read the stored snapshot to inherit its settings: %w", err)
	}
	if snap == nil {
		return cfg, nil // first run of this dataset: nothing to inherit
	}
	old := snap.Config
	cfg.Threads = old.Threads
	cfg.DurationSec = old.DurationSec
	cfg.Rounds = old.Rounds
	cfg.CapacityRounds = old.CapacityRounds
	cfg.RateRampStart = old.RateRampStart
	cfg.RateRampEnd = old.RateRampEnd
	cfg.CooldownSec = old.CooldownSec
	cfg.PayloadValues = old.PayloadValues
	cfg.MaxErrorRate = old.MaxErrorRate
	cfg.ProbeRate = old.ProbeRate
	cfg.AuditCases = old.AuditCases
	cfg.SQLAudit = old.SQLAudit
	cfg.Seed = old.Seed
	cfg.ShuffleOrder = old.ShuffleOrder
	cfg.ORMConcurrency = old.ORMConcurrency
	if len(old.Connections) > 0 {
		cfg.Connections = append([]int(nil), old.Connections...)
	}
	cfg.EnergyDurationSec = old.EnergyDurationSec
	cfg.EnergyRounds = old.EnergyRounds
	cfg.IdleWindows = old.IdleWindows
	cfg.IdleWindowSec = old.IdleWindowSec
	cfg.IdleMaxSpread = old.IdleMaxSpread
	cfg.IdleMaxDrift = old.IdleMaxDrift
	return cfg, nil
}
