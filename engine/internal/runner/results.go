package runner

import (
	"errors"

	"benchplatform/internal/model"
	"benchplatform/internal/publish"
)

// fullScope reports whether a run covered every registered implementation and every endpoint of the
// suites it includes. Only such a run may update the published results: the fixed-rate levels of one
// suite are only comparable when all of its implementations were driven at the same offered load.
func fullScope(cfg model.RunConfig) bool {
	return len(cfg.Frameworks) == 0 && len(cfg.ORMs) == 0 && len(cfg.Languages) == 0 && len(cfg.Endpoints) == 0
}

// publishResults merges a completed run into the snapshot and renders results.json for the dashboard.
// A failure here never fails the run: the run itself is already stored.
func (r *Runner) publishResults(run *model.Run) {
	switch {
	case run.Config.NoPublish:
		r.Log.Info("dry run: results are stored with the run but not published")
		return
	case !fullScope(run.Config):
		r.Log.Warn("filtered run: stored with the run but not published (publishing needs every implementation and endpoint of a suite)")
		return
	}
	prev, err := r.St.LoadSnapshot()
	if err != nil {
		r.Log.Warn("unreadable snapshot ignored", "err", err)
		prev = nil
	}
	registered := map[string]bool{}
	for _, i := range r.Reg.List("") {
		registered[i.Kind+"/"+i.ID] = true
	}
	if err := r.St.SaveSnapshot(publish.Merge(prev, run, registered)); err != nil {
		r.Log.Error("saving the snapshot", "err", err)
		return
	}
	path, err := r.Republish()
	switch {
	case err != nil:
		r.Log.Error("publishing results.json", "err", err)
	case path != "":
		r.Log.Info("results published", "file", path)
	}
}

// Republish renders results.json from the stored snapshot and returns its path ("" when publishing
// is disabled). It is also what `benchd export` runs, e.g. after upgrading the dashboard schema.
func (r *Runner) Republish() (string, error) {
	snap, err := r.St.LoadSnapshot()
	if err != nil {
		return "", err
	}
	if snap == nil {
		return "", errors.New("no results yet: complete a benchmark run first")
	}
	if r.P.PublishDir == "" {
		return "", nil
	}
	history, err := r.St.List()
	if err != nil {
		return "", err
	}
	b, err := publish.Build(snap, history)
	if err != nil {
		return "", err
	}
	return publish.Write(r.P.PublishDir, b)
}
