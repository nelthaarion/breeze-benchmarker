package dut

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// External AC power metering.
//
// RAPL covers the CPU package and (where a dram domain exists) the memory controller. It does not
// cover disks, NICs, fans, VRM and PSU losses or the rest of the board, so a whole-server figure
// cannot be derived from it. This file adds an INDEPENDENT source for that figure: a wall-socket
// meter, a smart PDU outlet or a BMC power sensor, read over HTTP.
//
// The rule the platform enforces: whole-server energy is reported only when such a meter is
// actually attached and its readings validate. RAPL numbers are never scaled, extrapolated or
// relabelled into whole-system energy.

// HTTPMeter reads an external power meter that answers with JSON.
//
// The endpoint must return an object with at least a power reading in watts, and ideally a
// cumulative energy counter in joules or watt-hours:
//
//	{"power_w": 142.5, "energy_j": 918273.4}
//	{"power_w": 142.5, "energy_wh": 255.1}
//	{"power": 142.5}
//
// Cumulative energy is preferred: integrating a sampled power reading loses whatever happens
// between samples, while a counter does not.
type HTTPMeter struct {
	URL    string
	Token  string
	HC     *http.Client
	Source string // what the meter is, recorded with the result
}

// NewHTTPMeter builds a meter client; url == "" means no meter is attached.
func NewHTTPMeter(url, token, source string) *HTTPMeter {
	if strings.TrimSpace(url) == "" {
		return nil
	}
	if source == "" {
		source = "external AC power meter at " + url
	}
	return &HTTPMeter{URL: url, Token: token, Source: source, HC: &http.Client{Timeout: 5 * time.Second}}
}

func (m *HTTPMeter) Describe() string { return m.Source }

// Read returns the instantaneous power in watts and the meter's cumulative energy in joules.
// A cumulative value of 0 means the meter does not expose one.
func (m *HTTPMeter) Read(ctx context.Context) (float64, float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL, nil)
	if err != nil {
		return 0, 0, err
	}
	if m.Token != "" {
		req.Header.Set("Authorization", "Bearer "+m.Token)
	}
	resp, err := m.HC.Do(req)
	if err != nil {
		return 0, 0, fmt.Errorf("power meter %s: %w", m.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return 0, 0, fmt.Errorf("power meter %s: status %d: %s", m.URL, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var raw struct {
		PowerW   *float64 `json:"power_w"`
		Power    *float64 `json:"power"`
		Watts    *float64 `json:"watts"`
		EnergyJ  *float64 `json:"energy_j"`
		EnergyWh *float64 `json:"energy_wh"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&raw); err != nil {
		return 0, 0, fmt.Errorf("power meter %s: unreadable JSON: %w", m.URL, err)
	}
	var w float64
	switch {
	case raw.PowerW != nil:
		w = *raw.PowerW
	case raw.Power != nil:
		w = *raw.Power
	case raw.Watts != nil:
		w = *raw.Watts
	default:
		return 0, 0, fmt.Errorf("power meter %s: no power_w field in the response", m.URL)
	}
	if w <= 0 {
		return 0, 0, fmt.Errorf("power meter %s reported %.3f W, which cannot be a running server", m.URL, w)
	}
	var j float64
	switch {
	case raw.EnergyJ != nil:
		j = *raw.EnergyJ
	case raw.EnergyWh != nil:
		j = *raw.EnergyWh * 3600
	}
	return w, j, nil
}

// WallEnergy is the whole-server energy of one window, taken from an external meter.
type WallEnergy struct {
	Available bool    `json:"available"`
	Source    string  `json:"source,omitempty"`
	EnergyJ   float64 `json:"energy_j,omitempty"`
	PowerW    float64 `json:"power_w,omitempty"`
	Method    string  `json:"method,omitempty"` // "counter" or "mean_power"
	Reason    string  `json:"reason,omitempty"`
}

// WallEnergyOf derives the whole-server energy of a window from two samples. It prefers the meter's
// cumulative counter and falls back to the mean of the two power readings, saying which it used.
// It returns Available=false - never a fabricated number - when no meter supplied readings.
func WallEnergyOf(before, after Sample, seconds float64, source string) WallEnergy {
	if before.WallPowerW == nil || after.WallPowerW == nil {
		return WallEnergy{Reason: "no external power meter is attached; whole-server energy is never derived from CPU counters"}
	}
	if seconds <= 0 {
		return WallEnergy{Reason: "the window has no duration"}
	}
	if before.WallEnergyJ != nil && after.WallEnergyJ != nil && *after.WallEnergyJ > *before.WallEnergyJ {
		j := *after.WallEnergyJ - *before.WallEnergyJ
		return WallEnergy{Available: true, Source: source, EnergyJ: j, PowerW: j / seconds, Method: "counter"}
	}
	w := (*before.WallPowerW + *after.WallPowerW) / 2
	if w <= 0 {
		return WallEnergy{Reason: "the external meter reported no power"}
	}
	return WallEnergy{Available: true, Source: source, EnergyJ: w * seconds, PowerW: w, Method: "mean_power"}
}
