// Package export renders results as CSV. A suite is always required so framework and ORM
// results can never end up in the same file.
package export

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"

	"benchplatform/internal/model"
	"benchplatform/internal/spec"
)

var header = []string{"run_id", "kind", "id", "name", "language", "declared_version", "endpoint", "method", "path",
	"connections", "level_kind", "fraction", "target_rps", "rate_ramp_start", "rate_ramp_end", "saturated", "scope", "valid", "requests", "errors", "probe_failures"}

func num(m model.Metric) string {
	if !m.Available || m.Value == nil {
		return "" // unavailable metrics are blank, never zero
	}
	return strconv.FormatFloat(*m.Value, 'g', -1, 64)
}

func f(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

// WriteCSV writes one row per round plus one "median" row per level of every endpoint.
func WriteCSV(w io.Writer, run *model.Run, suite string) error {
	if suite != model.SuiteFramework && suite != model.SuiteORM {
		return fmt.Errorf("suite must be %q or %q", model.SuiteFramework, model.SuiteORM)
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(append(append([]string{}, header...), model.MetricOrder...)); err != nil {
		return err
	}
	for _, ir := range run.Integrations {
		if ir.Kind != suite {
			continue
		}
		for _, er := range ir.Endpoints {
			if !spec.ValidID(er.Endpoint) {
				continue // a route removed from the contract is not exported
			}
			for _, l := range er.Levels {
				base := []string{run.ID, ir.Kind, ir.ID, ir.Name, ir.Language, ir.Version, er.Endpoint, er.Method, er.Path,
					strconv.Itoa(er.Connections), l.Kind, f(l.Fraction), f(l.TargetRPS), strconv.Itoa(l.RateRampStart), strconv.Itoa(l.RateRampEnd), strconv.FormatBool(l.Saturated)}
				for _, rd := range l.Rounds {
					row := append(append([]string{}, base...), "round_"+strconv.Itoa(rd.Round), strconv.FormatBool(er.Valid),
						strconv.FormatInt(rd.Requests, 10), strconv.FormatInt(rd.Errors, 10), strconv.FormatInt(rd.Probes.Failed, 10))
					for _, k := range model.MetricOrder {
						row = append(row, num(rd.Metrics[k]))
					}
					if err := cw.Write(row); err != nil {
						return err
					}
				}
				summaryLabel := "median"
				if l.Kind == "ramp" {
					summaryLabel = "pooled"
				}
				row := append(append([]string{}, base...), summaryLabel, strconv.FormatBool(er.Valid), "", "", "")
				for _, k := range model.MetricOrder {
					ag := l.Aggregate[k]
					if ag.PooledRequired && ag.PooledValue != nil {
						row = append(row, f(*ag.PooledValue))
					} else if !ag.PooledRequired && ag.Available && ag.Summary != nil {
						row = append(row, f(ag.Summary.Median))
					} else {
						row = append(row, "")
					}
				}
				if err := cw.Write(row); err != nil {
					return err
				}
			}
		}
	}
	cw.Flush()
	return cw.Error()
}
