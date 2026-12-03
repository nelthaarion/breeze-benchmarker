package runner

import (
	"fmt"
	"strconv"

	"benchplatform/internal/config"
	"benchplatform/internal/model"
	"benchplatform/internal/spec"
	"benchplatform/internal/store"
)

// Coverage describes how much of one implementation's requested measurement matrix is present in
// the current snapshot. Coverage is a planning hint only: run still rebuilds the target and verifies
// its fingerprint before reusing any stored measurement.
type Coverage struct {
	Kind    string
	ID      string
	State   string // complete, partial, missing
	Present int
	Total   int
	Invalid int
	Missing []string
}

// InspectCoverage reads the canonical snapshot and checks every endpoint/connection pair requested.
// It intentionally does not trust results.json for reuse: that file is a dashboard projection and
// does not contain the build fingerprint required to prove a measurement still belongs to this code.
func InspectCoverage(st *store.Store, reg *config.Registry, kind, id string, connections []int, rateStart, rateEnd int, ormConcurrency ...int) ([]Coverage, error) {
	if st == nil || reg == nil {
		return nil, fmt.Errorf("coverage inspection requires a store and registry")
	}
	snap, err := st.LoadSnapshot()
	if err != nil {
		return nil, fmt.Errorf("read benchmark snapshot: %w", err)
	}
	stored := map[string]*model.IntegrationResult{}
	requiredRounds := 2
	if snap != nil {
		for _, ir := range snap.Integrations {
			if ir != nil {
				stored[ir.Kind+"/"+ir.ID] = ir
			}
		}
		// Coverage is judged against the dataset's own settings: a ramp is complete when it carries the
		// number of rounds that dataset was measured with. Energy repetitions only apply when the
		// dataset was actually measured with energy; on a host without RAPL the ramp uses the ordinary
		// round count, and requiring energy_rounds here would report every stored endpoint as missing.
		requiredRounds = snap.Config.Rounds
		if snap.Environment != nil && snap.Environment.PowerAvailable {
			if n := snap.Config.EnergyRoundCount(); n > 0 {
				requiredRounds = n
			}
		}
		if requiredRounds <= 0 {
			requiredRounds = 2
		}
	}
	var out []Coverage
	for _, impl := range reg.List(kind) {
		if id != "" && impl.ID != id {
			continue
		}
		coverage := Coverage{Kind: impl.Kind, ID: impl.ID}
		ir := stored[impl.Kind+"/"+impl.ID]
		endpoints := spec.BySuite(impl.Kind, nil)
		cs := model.RunConfig{Connections: connections}
		if len(ormConcurrency) > 0 {
			cs.ORMConcurrency = ormConcurrency[0]
		}
		for _, ep := range endpoints {
			for _, conn := range cs.ConnectionsFor(impl.Kind) {
				coverage.Total++
				er := findEndpoint(ir, ep.ID, conn)
				label := ep.ID + "@" + strconv.Itoa(conn)
				if ir == nil || ir.Status != "ok" || er == nil || (impl.Kind == model.SuiteORM && er.Method != "DIRECT") || !settled(er, rateStart, rateEnd, requiredRounds) {
					coverage.Missing = append(coverage.Missing, label)
					continue
				}
				coverage.Present++
				if !er.Valid {
					coverage.Invalid++
				}
			}
		}
		switch {
		case coverage.Present == coverage.Total && coverage.Total > 0:
			coverage.State = "complete"
		case coverage.Present > 0:
			coverage.State = "partial"
		default:
			coverage.State = "missing"
		}
		out = append(out, coverage)
	}
	if id != "" && len(out) == 0 {
		return nil, fmt.Errorf("no registered %s implementation %q", kind, id)
	}
	return out, nil
}
