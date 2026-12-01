package main

import "testing"

// Two implementations with the same display name must keep their own win counts.
func TestWinsAreCountedPerImplementationNotPerName(t *testing.T) {
	ws := []Winner{
		{Winner: "Gin", WinnerID: "go-gin"},
		{Winner: "Gin", WinnerID: "go-gin-trial"},
		{Winner: "Gin", WinnerID: "go-gin-trial"},
		{Winner: "Breeze", WinnerID: "go-breeze"},
	}
	got := countWins(ws)
	if got["go-gin"] != 1 || got["go-gin-trial"] != 2 || got["go-breeze"] != 1 || len(got) != 3 {
		t.Fatalf("wins per id: %v", got)
	}
}

func TestWinnersCarryTheImplementationID(t *testing.T) {
	one, two := 100.0, 50.0
	row := func(id, name string, v *float64, rank int) Row {
		return Row{ID: id, Name: name, Language: "go", Valid: true, Cells: map[string]Cell{allMetrics[0].Key: {Value: v, Rank: rank}}}
	}
	rep := &Report{Endpoints: []EndpointReport{{Endpoint: "plaintext", Name: "Plain text", Method: "GET", Path: "/",
		Rows: []Row{row("go-gin", "Gin", &two, 2), row("go-gin-trial", "Gin", &one, 1)}}}}
	ws := winners("/frameworks", rep)
	if len(ws) != 1 || ws[0].WinnerID != "go-gin-trial" || ws[0].Winner != "Gin" {
		t.Fatalf("winner: %+v", ws)
	}
}

func TestPercentilesAvailableTogetherInBothSuites(t *testing.T) {
	for _, suite := range []string{"framework", "orm"} {
		counts := map[string]int{}
		for _, m := range tableCols(suite) {
			counts[m.Key]++
		}
		for _, key := range []string{"latency_p50_ms", "latency_p90_ms", "latency_p99_ms"} {
			if counts[key] != 1 {
				t.Fatalf("%s: %s appears %d times", suite, key, counts[key])
			}
			m := metricByKey(suite, key)
			if m.Unit != "ms" || m.Higher {
				t.Fatalf("invalid latency metric: %+v", m)
			}
		}
	}
}

// ---------------------------------------------------------------- energy presentation

// Visible energy columns must describe actual measurements, not deprecated CPU-share estimates.
func TestEnergyColumnsExposeMeasurementsAndHideDeprecatedRequestPowerEstimates(t *testing.T) {
	byKey := map[string]metricCol{}
	for _, m := range allMetrics {
		byKey[m.Key] = m
	}
	for _, tc := range []struct{ key, mustContain string }{
		{"package_energy_j", "CPU package energy"},
		{"package_power_w", "CPU package power"},
		{"dynamic_package_energy_j", "Dynamic package energy"},
		{"energy_per_success_j", "Dynamic energy per request"},
		{"wall_energy_j", "Whole-server energy"},
	} {
		m, ok := byKey[tc.key]
		if !ok {
			t.Errorf("%s has no column", tc.key)
			continue
		}
		if !contains(m.Label, tc.mustContain) {
			t.Errorf("%s is labelled %q, which does not say %q", tc.key, m.Label, tc.mustContain)
		}
	}
	for _, key := range []string{"attributed_energy_per_request_j", "attributed_power_w"} {
		if _, ok := byKey[key]; ok {
			t.Errorf("deprecated metric %s must not be exposed", key)
		}
	}
}

func TestNoEnergyColumnClaimsToBeExactApplicationEnergy(t *testing.T) {
	for _, m := range allMetrics {
		if !energyMetric(m.Key) {
			continue
		}
		text := m.Label + " " + m.Note
		for _, forbidden := range []string{"exact application", "exact process", "per-process energy of"} {
			if contains(text, forbidden) {
				t.Errorf("%s claims %q: %s", m.Key, forbidden, text)
			}
		}
	}
	pkg := metricByKey("framework", "package_energy_j")
	if !contains(pkg.Note, "Not per-process energy") {
		t.Errorf("the package column must state that it is not per-process energy: %q", pkg.Note)
	}
}

func TestDeprecatedRequestPowerEstimatesAreNotExposed(t *testing.T) {
	for _, key := range []string{"attributed_energy_per_request_j", "attributed_power_w", "attributed_energy_per_operation_j"} {
		if !estimateMetric(key) {
			t.Errorf("%s must be classified as an estimate", key)
		}
	}
	for _, key := range []string{"attributed_energy_per_request_j", "attributed_power_w"} {
		for _, m := range allMetrics {
			if m.Key == key {
				t.Errorf("deprecated metric %s must not be in the visible metric catalogue", key)
			}
		}
	}
}

func TestTheEndpointTableKeepsOneEnergyColumnPerQuestion(t *testing.T) {
	cols := map[string]bool{}
	for _, m := range tableCols("framework") {
		cols[m.Key] = true
	}
	if !cols["energy_per_success_j"] {
		t.Error("the table must show what a request costs")
	}
	if cols["attributed_energy_per_request_j"] || cols["attributed_power_w"] {
		t.Error("deprecated request/power estimates must not be shown in endpoint tables")
	}
	for _, absolute := range []string{"package_energy_j", "dynamic_package_energy_j", "package_power_w", "wall_energy_j"} {
		if cols[absolute] {
			t.Errorf("%s is a per-window absolute and belongs in the comparison charts, not the table", absolute)
		}
	}
}

func TestQualityTextNeverPresentsAnEstimateAsAMeasurement(t *testing.T) {
	if !contains(qualityText(qualityShared), "ESTIMATE") {
		t.Errorf("shared-host text: %q", qualityText(qualityShared))
	}
	if contains(qualityText(qualityShared), "comparable)") {
		t.Errorf("a shared-host estimate must not be called comparable: %q", qualityText(qualityShared))
	}
	if !contains(qualityText(qualityIsolated), "hardware counters") {
		t.Errorf("isolated text: %q", qualityText(qualityIsolated))
	}
	if qualityText("") != "unavailable" || qualityText(qualityNone) != "unavailable" {
		t.Errorf("unknown quality must read as unavailable")
	}
}

func TestEnergyLanePrefersTheMeasurementOverTheEstimate(t *testing.T) {
	v := 0.004
	rep := &Report{
		Energy: &EnergyInfo{Quality: qualityIsolated},
		Endpoints: []EndpointReport{{Endpoint: "json", Rows: []Row{{ID: "go-gin", Name: "Gin", Valid: true, Cells: map[string]Cell{
			"energy_per_success_j":            {Value: &v, Kind: "derived", Quality: qualityIsolated},
			"attributed_energy_per_request_j": {Value: &v, Kind: "estimate", Quality: qualityIsolated},
		}}}}},
	}
	var lane Lane
	energyLane(&lane, rep, []LaneRow{{ID: "go-gin", Name: "Gin"}})
	if lane.EnergyTitle != "Dynamic energy per request" {
		t.Fatalf("the hardware measurement must be preferred, got %q", lane.EnergyTitle)
	}
	if len(lane.Energy) != 1 {
		t.Fatalf("the list must be filled: %+v", lane.Energy)
	}
	if lane.EnergyWarning != "" {
		t.Fatalf("an isolated-DUT measurement needs no warning, got %q", lane.EnergyWarning)
	}
	if !contains(lane.EnergyQuality, "hardware counters") {
		t.Fatalf("the lane must state its measurement quality: %q", lane.EnergyQuality)
	}
}

func TestEnergyLaneWarnsOnASharedHost(t *testing.T) {
	v := 0.004
	rep := &Report{
		Energy: &EnergyInfo{Quality: qualityShared},
		Endpoints: []EndpointReport{{Endpoint: "json", Rows: []Row{{ID: "go-gin", Name: "Gin", Valid: true, Cells: map[string]Cell{
			"energy_per_success_j": {Value: &v, Kind: "derived", Quality: qualityShared},
		}}}}},
	}
	var lane Lane
	energyLane(&lane, rep, []LaneRow{{ID: "go-gin", Name: "Gin"}})
	if lane.EnergyWarning == "" || !contains(lane.EnergyWarning, "same CPU packages") {
		t.Fatalf("a shared-host list must warn the reader: %q", lane.EnergyWarning)
	}
	if !contains(lane.EnergyQuality, "ESTIMATE") {
		t.Fatalf("quality line: %q", lane.EnergyQuality)
	}
}

func TestEnergyLaneDoesNotFallBackToDeprecatedEstimate(t *testing.T) {
	v := 0.004
	rep := &Report{
		Energy: &EnergyInfo{Quality: qualityShared},
		Endpoints: []EndpointReport{{Endpoint: "json", Rows: []Row{{ID: "go-gin", Name: "Gin", Valid: true, Cells: map[string]Cell{
			"energy_per_success_j":            {Reason: "no stable paired idle baseline"},
			"attributed_energy_per_request_j": {Value: &v, Kind: "estimate", Quality: qualityShared},
		}}}}},
	}
	var lane Lane
	energyLane(&lane, rep, []LaneRow{{ID: "go-gin", Name: "Gin"}})
	if len(lane.Energy) != 0 {
		t.Fatalf("deprecated estimate must not be used as a fallback: %+v", lane.Energy)
	}
	if lane.EnergyTitle != "Energy per request" {
		t.Fatalf("title %q", lane.EnergyTitle)
	}
}

func TestEnergyLaneExplainsAnEmptyList(t *testing.T) {
	rep := &Report{Energy: &EnergyInfo{Quality: qualityNone, Reason: "no powercap on this host"},
		Endpoints: []EndpointReport{{Endpoint: "json", Rows: []Row{{ID: "go-gin", Name: "Gin", Valid: true, Cells: map[string]Cell{}}}}}}
	var lane Lane
	energyLane(&lane, rep, []LaneRow{{ID: "go-gin", Name: "Gin"}})
	if len(lane.Energy) != 0 {
		t.Fatal("nothing may be listed without data")
	}
	if !contains(lane.EnergyNote, "benchd agent") || !contains(lane.EnergyNote, "no powercap on this host") {
		t.Fatalf("the note must explain how to get a measurement and why there is none: %q", lane.EnergyNote)
	}
}

func TestEnvironmentPanelShowsTheMeasurementTopology(t *testing.T) {
	e := &Env{CPUModel: "Xeon", LogicalCPUs: 32, PowerAvailable: true,
		EnergyMethodology: "breeze-energy/3", EnergyQuality: qualityIsolated,
		DUTHost: "dut-01", DUTCPUModel: "Xeon", DUTLogicalCPUs: 32, DUTAgent: "remote DUT agent http://dut-01:8100",
		CPUPackages: 2, RAPLDomains: []string{"package-0", "package-1"}, CgroupV2: true,
		LoadgenHost: "loadgen-01", LoadgenIsolated: true, ExternalMeter: "lab PDU"}
	got := map[string]string{}
	for _, kv := range envKV(e) {
		got[kv.K] = kv.V
	}
	for _, k := range []string{"Energy methodology", "Energy measurement", "Measurement topology",
		"Device under test", "DUT measurement agent", "CPU packages measured", "RAPL domains",
		"cgroup v2 accounting", "External AC power meter"} {
		if got[k] == "" {
			t.Errorf("the environment panel must show %q", k)
		}
	}
	if !contains(got["Measurement topology"], "isolated") {
		t.Errorf("topology: %q", got["Measurement topology"])
	}
	if !contains(got["Load generator"], "loadgen-01") {
		t.Errorf("the load generator's machine must be named: %q", got["Load generator"])
	}
}

func TestEnvironmentPanelCallsOutASharedHost(t *testing.T) {
	e := &Env{CPUModel: "Xeon", PowerAvailable: true, EnergyQuality: qualityShared, LoadgenIsolated: false}
	got := map[string]string{}
	for _, kv := range envKV(e) {
		got[kv.K] = kv.V
	}
	if !contains(got["Measurement topology"], "ESTIMATES") {
		t.Errorf("a shared host must be called out: %q", got["Measurement topology"])
	}
	if !contains(got["Energy measurement"], "ESTIMATE ONLY") {
		t.Errorf("energy measurement line: %q", got["Energy measurement"])
	}
}

func TestPerRequestJoulesAreRescaledToMillijoules(t *testing.T) {
	v := 0.004
	b := &Bundle{Suites: map[string]*SuiteData{"framework": {Views: []View{{Report: &Report{
		Endpoints: []EndpointReport{{Rows: []Row{{Cells: map[string]Cell{
			"energy_per_success_j":     {Value: &v},
			"dynamic_package_energy_j": {Value: &v}, // an absolute window energy: stays in joules
		}}}}},
	}}}}}}
	scaleEnergy(b)
	cells := b.Suites["framework"].Views[0].Report.Endpoints[0].Rows[0].Cells
	if *cells["energy_per_success_j"].Value != 4 {
		t.Fatalf("per-request energy must be shown in mJ, got %v", *cells["energy_per_success_j"].Value)
	}
	if *cells["dynamic_package_energy_j"].Value != 0.004 {
		t.Fatalf("an absolute window energy must stay in joules, got %v", *cells["dynamic_package_energy_j"].Value)
	}
}

func TestDashboardRefusesAnOlderSchema(t *testing.T) {
	if supportedSchema != 4 {
		t.Fatalf("the dashboard must track the v4 schema (energy methodology v3 + pooled percentiles), got %d", supportedSchema)
	}
}

func contains(haystack, needle string) bool {
	return len(needle) == 0 || len(haystack) >= len(needle) && indexOf(haystack, needle) >= 0
}

func indexOf(h, n string) int {
	for i := 0; i+len(n) <= len(h); i++ {
		if h[i:i+len(n)] == n {
			return i
		}
	}
	return -1
}
