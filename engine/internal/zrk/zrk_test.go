package zrk

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleSummary = `{
  "zrk_version":"3.0.5",
  "config":{"closed":false,"connections":64,"duration_s":20,"target_rate":1200},
  "duration_s":20.002,
  "requests":23990,
  "bytes":21500000,
  "achieved_rate":1199.8,
  "target_rate":1200,
  "rate_ratio":0.9998,
  "error_rate":0.0005,
  "max_schedule_lag_us":84,
  "latency_histogram":"HISTFAKEBASE64",
  "latency_us":{"min":106,"mean":422.0,"stdev":1222.9,"max":13991,"p50":251,"p75":337,"p90":471,"p99":1913,"p99_9":13364,"p99_99":13988},
  "status_codes":{"1xx":0,"2xx":23990,"3xx":0,"4xx":0,"5xx":0},
  "errors":{"connect":1,"read":2,"write":0,"timeout":3,"deadline":4,"non_2xx_3xx":5},
  "workload":{"thread_share":0.0049,"next":{"calls":100,"total_ms":1.2}}
}`

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestParseSummary(t *testing.T) {
	r, err := ParseSummary([]byte(sampleSummary), true)
	if err != nil {
		t.Fatal(err)
	}
	if r.Requests != 23990 || r.Bytes != 21500000 || r.Errors() != 15 || r.NonOK != 5 {
		t.Fatalf("counts: %+v errors=%d", r, r.Errors())
	}
	if math.Abs(float64(r.DurationUS)-20_002_000) >= 1e-6 || !near(r.RPS, 1199.8) || !near(r.RateRatio, 0.9998) {
		t.Fatalf("rate/duration: %+v", r)
	}
	if !near(r.ErrorRate, 0.0005) || !r.HasErrorRate || !near(r.WorkloadShare, 0.0049) {
		t.Fatalf("error/workload: %+v", r)
	}
	if !near(r.P50, 251) || !near(r.P90, 471) || !near(r.P99, 1913) || !near(r.MaxScheduleLagUS, 84) || !r.Corrected {
		t.Fatalf("latency/diagnostics: %+v", r)
	}
}

func TestClosedSummaryIsNotMarkedCorrected(t *testing.T) {
	r, err := ParseSummary([]byte(sampleSummary), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Corrected {
		t.Fatal("--closed latency must not be labelled CO-corrected")
	}
}

func TestParseHDRP95(t *testing.T) {
	hdr := []byte("Value Percentile TotalCount 1/(1-Percentile)\n1.000 0.500000 100 2.00\n3.500 0.950000 190 20.00\n")
	if got := ParseHDRP95(hdr); !near(got, 3500) {
		t.Fatalf("p95=%vµs, want 3500µs", got)
	}
}

func TestArgsDistinguishClosedFromFixedRateAndUseScriptLongFlag(t *testing.T) {
	base := Spec{Threads: 4, Connections: 64, DurationSec: 20, TimeoutSec: 5, URL: "http://sut:8080"}
	closed := base
	closed.Closed = true
	args, err := closed.Args("s.lua", "summary.json", "series.ndjson", "latency.hgrm")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--closed") || strings.Contains(joined, "-R ") || !strings.Contains(joined, "--script s.lua") {
		t.Fatalf("wrong closed-loop args: %s", joined)
	}
	if strings.Contains(joined, "-s s.lua") {
		t.Fatalf("-s must not be used as Lua script option: %s", joined)
	}
	fixed := base
	fixed.Rate = 1234
	args, err = fixed.Args("s.lua", "summary.json", "series.ndjson", "latency.hgrm")
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(args, " ")
	if !strings.Contains(joined, "-R 1234") || strings.Contains(joined, "--closed") {
		t.Fatalf("wrong fixed-rate args: %s", joined)
	}
	ramp := base
	ramp.Rate, ramp.RateEnd = 100, 5000
	args, err = ramp.Args("s.lua", "summary.json", "series.ndjson", "latency.hgrm")
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(args, " ")
	if !strings.Contains(joined, "-R 100:5000") || !strings.Contains(joined, "--latency --hdr latency.hgrm") {
		t.Fatalf("one ramp invocation must produce the whole native histogram: %s", joined)
	}
}

func TestRunReadsNativeJSONNDJSONAndHDRArtifacts(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-zrk")
	script := `#!/bin/sh
report=""; series=""; hdr=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --output) report="$2"; shift 2 ;;
    --timeseries) series="$2"; shift 2 ;;
    --hdr) hdr="$2"; shift 2 ;;
    *) shift ;;
  esac
done
cat > "$report" <<'JSON'
` + sampleSummary + `
JSON
printf '%s\n' '{"t":1,"achieved_rate":1199.8,"requests":1200}' > "$series"
printf '%s\n' 'Value Percentile TotalCount 1/(1-Percentile)' '3.500 0.950000 190 20.00' > "$hdr"
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	r, _, _, err := Run(context.Background(), Spec{Bin: bin, URL: "http://127.0.0.1:8080", Threads: 2,
		Connections: 10, DurationSec: 1, Rate: 100, TimeoutSec: 2, Script: ScriptParams{}})
	if err != nil {
		t.Fatal(err)
	}
	if !near(r.P95, 3500) || r.Requests != 23990 || !strings.Contains(r.Raw, "ZRK TIME SERIES NDJSON") || !strings.Contains(r.Raw, "achieved_rate") {
		t.Fatalf("missing parsed data/raw artifacts: %+v raw=%s", r, r.Raw)
	}
}

func TestRunCollectsP50P90P99WithOneProcess(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-zrk")
	calls := filepath.Join(dir, "calls")
	script := `#!/bin/sh
printf 'run\n' >> '` + calls + `'
report=""
while [ "$#" -gt 0 ]; do
 case "$1" in --output) report="$2"; shift 2 ;; *) shift ;; esac
done
cat > "$report" <<'JSON'
` + sampleSummary + `
JSON
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	r, _, _, err := Run(context.Background(), Spec{Bin: bin, URL: "http://sut:8080", Threads: 1, Connections: 1, DurationSec: 1, Rate: 100, TimeoutSec: 2})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "run\n" {
		t.Fatalf("unexpected duplicate invocations: %q", b)
	}
	if !near(r.P50, 251) || !near(r.P90, 471) || !near(r.P99, 1913) {
		t.Fatalf("all native percentiles required without an HDR file: %+v", r)
	}
}

func TestHDRP95UsesClosestCheckpointRegardlessOfRowOrder(t *testing.T) {
	hdr := []byte("Value Percentile TotalCount 1/(1-Percentile)\n9.000 0.990000 99 100\n3.000 0.950000 95 20\n7.000 0.970000 97 33\n")
	if got := ParseHDRP95(hdr); !near(got, 3000) {
		t.Fatalf("p95=%g; want 3000us", got)
	}
	if got := ParseHDRP95([]byte("NaN 0.95\n+Inf 0.95\n1.0 1.1\n")); got != 0 {
		t.Fatalf("invalid histogram must not produce p95: %g", got)
	}
}
