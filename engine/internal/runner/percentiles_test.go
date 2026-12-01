package runner

import (
        "bytes"
        "encoding/base64"
        "encoding/binary"
        "encoding/csv"
        "encoding/json"
        "math"
        "strconv"
        "testing"

        hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"

        "benchplatform/internal/export"
        "benchplatform/internal/model"
        "benchplatform/internal/publish"
)

func percentileRound(t *testing.T, suite string, round int, values []int64) model.RoundResult {
        t.Helper()
        rr, _, _ := buildRound(synthetic())
        rr.Round = round
        rr.LatencySamples = int64(len(values))

        set := func(key string, us float64) {
                rr.Metrics[key] = model.Measured(key, us/1000, "test histogram")
        }
        if suite == model.SuiteFramework {
                rr.LatencyHistogram = encodedZRKHistogram(t, values...)
                rr.LatencyHistogramFormat = zrkHistogramFormat
                h, err := hdrhistogramDecodeForTest(rr.LatencyHistogram)
                if err != nil {
                        t.Fatal(err)
                }
                set(model.MLatAvg, h.Mean())
                set(model.MLatP50, float64(h.ValueAtQuantile(50)))
                set(model.MLatP90, float64(h.ValueAtQuantile(90)))
                set(model.MLatP95, float64(h.ValueAtQuantile(95)))
                set(model.MLatP99, float64(h.ValueAtQuantile(99)))
                set(model.MLatP999, float64(h.ValueAtQuantile(99.9)))
                return rr
        }

        var bins [ormHistogramBuckets]uint64
        var sum float64
        for _, us := range values {
                index := int(math.Ceil(math.Log(math.Max(1, float64(us))) / math.Log(1.01)))
                if index < 0 {
                        index = 0
                }
                if index >= ormHistogramBuckets {
                        index = ormHistogramBuckets - 1
                }
                bins[index]++
                sum += float64(us)
        }
        data := make([]byte, ormHistogramBuckets*8)
        for i, count := range bins {
                binary.LittleEndian.PutUint64(data[i*8:], count)
        }
        rr.LatencyHistogram = base64.StdEncoding.EncodeToString(data)
        rr.LatencyHistogramFormat = ormHistogramFormat
        set(model.MLatAvg, sum/float64(len(values)))
        for key, q := range map[string]float64{
                model.MLatP50: .50, model.MLatP90: .90, model.MLatP95: .95,
                model.MLatP99: .99, model.MLatP999: .999,
        } {
                rank := uint64(math.Ceil(q * float64(len(values))))
                var seen uint64
                for i, count := range bins {
                        seen += count
                        if seen >= rank {
                                set(key, math.Pow(1.01, float64(i)))
                                break
                        }
                }
        }
        return rr
}

func hdrhistogramDecodeForTest(encoded string) (*hdrhistogram.Histogram, error) {
        return hdrhistogram.Decode([]byte(encoded))
}

// Trace two complete benchmark rounds through the same pooled aggregate, JSON, publication and
// CSV paths as a real run. Each round carries one complete histogram; no invocation is per percentile.
func TestPooledPercentilesSurviveJSONCSVAndPublishedViews(t *testing.T) {
        for _, suite := range []string{model.SuiteFramework, model.SuiteORM} {
                t.Run(suite, func(t *testing.T) {
                        endpoint := "json"
                        if suite == model.SuiteORM {
                                endpoint = "orm_single"
                        }
                        rounds := []model.RoundResult{
                                percentileRound(t, suite, 1, []int64{1000, 2000, 3000, 4000}),
                                percentileRound(t, suite, 2, []int64{50000, 60000, 70000, 80000}),
                        }
                        level := levelOf("ramp", 0, 2550, rounds)
                        level.RateRampStart, level.RateRampEnd = 100, 5000
                        // The pooled percentiles are whatever the merged histogram actually reports. The two
                        // drivers rank differently by design: Zrk's HDR histogram places q=90 of 8 samples at the
                        // 7th value (~70 ms here), the direct ORM driver's geometric histogram uses the classic
                        // ceil-rank and lands on the 8th (~80 ms). p50 is the 4th and p95+ the 8th value in both.
                        want := map[string]float64{
                                model.MLatAvg:  33.75,
                                model.MLatP50:  4.0,
                                model.MLatP95:  80.0,
                                model.MLatP99:  80.0,
                                model.MLatP999: 80.0,
                        }
                        want[model.MLatP90] = 70.0
                        if suite == model.SuiteORM {
                                want[model.MLatP90] = 80.0
                        }
                        er := &model.EndpointResult{Endpoint: endpoint, Connections: 128, Valid: true,
                                Levels: []*model.LevelResult{levelOf("capacity", 0, 2000, rounds), level}}
                        run := &model.Run{ID: "percentiles", Status: "completed", Environment: &model.Environment{},
                                Config: model.RunConfig{RateRampStart: 100, RateRampEnd: 5000},
                                Integrations: []*model.IntegrationResult{{Kind: suite, ID: "go-example", Name: "Example", Language: "go", Status: "ok",
                                        Endpoints: []*model.EndpointResult{er}}}}

                        // Run/store payload remains round-trippable with both raw rounds and pooled values.
                        data, err := json.Marshal(run)
                        if err != nil {
                                t.Fatal(err)
                        }
                        var copy model.Run
                        if err = json.Unmarshal(data, &copy); err != nil {
                                t.Fatal(err)
                        }
                        copied := copy.Integrations[0].Endpoints[0].Levels[1]
                        if len(copied.Rounds) != 2 || !copied.Aggregate[model.MLatP50].PooledRequired {
                                t.Fatalf("JSON lost rounds or pooled marker: %+v", copied)
                        }
                        for key, v := range want {
                                ag := copied.Aggregate[key]
				if ag.PooledValue == nil || math.Abs(*ag.PooledValue-v) > math.Max(.5, .01*v) { // 1% geometric buckets
                                        t.Fatalf("JSON pooled %s: %+v, want about %g", key, ag, v)
                                }
                        }

                        bundle, err := publish.Build(run, nil)
                        if err != nil {
                                t.Fatal(err)
                        }
                        views := bundle.Suites[suite].Views
                        if len(views) == 0 {
                                t.Fatal("no published views")
                        }
                        for _, view := range views {
                                for _, ep := range view.Report.Endpoints {
                                        for _, row := range ep.Rows {
                                                for key, v := range want {
                                                        cell := row.Cells[key]
							if cell.Value == nil || math.Abs(*cell.Value-v) > math.Max(.5, .01*v) {
                                                                t.Fatalf("published pooled %s: %+v, want about %g", key, cell, v)
                                                        }
                                                }
                                        }
                                }
                        }

                        var buf bytes.Buffer
                        if err = export.WriteCSV(&buf, run, suite); err != nil {
                                t.Fatal(err)
                        }
                        rows, err := csv.NewReader(&buf).ReadAll()
                        if err != nil {
                                t.Fatal(err)
                        }
                        col := map[string]int{}
                        for n, key := range rows[0] {
                                if _, ok := col[key]; ok {
                                        t.Fatalf("duplicate CSV column %s", key)
                                }
                                col[key] = n
                        }
                        pooledRow := rows[len(rows)-1]
                        if pooledRow[16] != "pooled" {
                                t.Fatalf("last CSV row should be pooled, got label %q", pooledRow[16])
                        }
                        for key, v := range want {
                                n, ok := col[key]
                                if !ok {
                                        t.Fatalf("missing CSV column %s", key)
                                }
                                got, parseErr := strconv.ParseFloat(pooledRow[n], 64)
				if parseErr != nil || math.Abs(got-v) > math.Max(.5, .01*v) {
                                        t.Fatalf("CSV pooled %s: %s (%v), want about %g", key, pooledRow[n], parseErr, v)
                                }
                        }
                })
        }
}
