package runner

import (
	"errors"
	"os"
	"path/filepath"

	"benchplatform/internal/model"
	"benchplatform/internal/publish"
)

// publishResults merges a completed run into the snapshot and renders results.json for the dashboard.
// A failure here never fails the run: the run itself is already stored.
func (r *Runner) publishResults(run *model.Run) {
	switch {
	case run.Config.NoPublish:
		r.Log.Info("dry run: results are stored with the run but not published")
		return
	}
	prev, err := r.St.LoadSnapshot()
	if err != nil {
		r.Log.Error("cannot publish without a readable canonical snapshot; leaving results.json unchanged", "err", err)
		return
	}
	if prev == nil && r.P.PublishDir != "" {
		path := filepath.Join(r.P.PublishDir, publish.FileName)
		if _, statErr := os.Stat(path); statErr == nil {
			r.Log.Error("refusing to replace an existing dashboard JSON without its canonical snapshot; restore /data/snapshot.json or move the legacy results.json aside and run a complete benchmark", "file", path)
			return
		} else if !errors.Is(statErr, os.ErrNotExist) {
			r.Log.Error("cannot check existing dashboard JSON; leaving it unchanged", "file", path, "err", statErr)
			return
		}
	}
	registered := map[string]bool{}
	for _, i := range r.Reg.List("") {
		registered[i.Kind+"/"+i.ID] = true
	}
	// Stored results from an unselected implementation may be retained only when its measurement
	// settings still match. The current run always replaces selected integrations.
	if prev != nil {
		oldConfig := prev.Config
		for _, ir := range prev.Integrations {
			if ir == nil || !registered[ir.Kind+"/"+ir.ID] {
				continue
			}
			if settingsSignature(oldConfig, r.sqlMode(oldConfig), ir.Kind) != settingsSignature(run.Config, r.sqlMode(run.Config), ir.Kind) ||
				!model.PerformanceCompatible(ir.EnvSig, prev.Environment, run.Environment, ir.Kind == model.SuiteORM) {
				registered[ir.Kind+"/"+ir.ID] = false
			}
		}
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
