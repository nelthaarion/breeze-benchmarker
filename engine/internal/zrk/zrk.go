package zrk

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Spec describes one Zrk invocation. Exactly one of Closed or Rate mode is selected.
type Spec struct {
	Bin         string
	Cpuset      string
	URL         string
	Threads     int
	Connections int
	DurationSec int
	Rate        int // rate at ramp start; ignored only when Closed is true
	RateEnd     int // rate at ramp end; 0 means constant Rate; ignored only when Closed is true
	TimeoutSec  int
	Closed      bool
	Script      ScriptParams
}

func (s Spec) Args(scriptPath, reportPath, seriesPath, hdrPath string) ([]string, error) {
	if s.Threads < 1 || s.Connections < 1 || s.DurationSec < 1 || s.TimeoutSec < 1 {
		return nil, fmt.Errorf("invalid zrk invocation settings: threads=%d connections=%d duration=%d timeout=%d", s.Threads, s.Connections, s.DurationSec, s.TimeoutSec)
	}
	if !s.Closed && (s.Rate < 1 || s.Rate > 10000000 || s.RateEnd < 0 || s.RateEnd > 10000000) {
		return nil, fmt.Errorf("rate-ramp endpoints must be between 1 and 10000000 ops/s")
	}
	args := []string{
		"-t", strconv.Itoa(s.Threads), "-c", strconv.Itoa(s.Connections),
		"-d", strconv.Itoa(s.DurationSec) + "s", "--timeout", strconv.Itoa(s.TimeoutSec) + "s",
		"--format", "json", "--output", reportPath, "--timeseries", seriesPath, "--latency", "--hdr", hdrPath,
		"--plain", "--script", scriptPath,
	}
	if s.Closed {
		args = append(args, "--closed")
	} else if s.RateEnd > 0 && s.RateEnd != s.Rate {
		args = append(args, "-R", strconv.Itoa(s.Rate)+":"+strconv.Itoa(s.RateEnd))
	} else {
		args = append(args, "-R", strconv.Itoa(s.Rate))
	}
	return append(args, s.URL), nil
}

// Run executes Zrk, parses its JSON summary, and returns the exact process wall-clock span.
func Run(ctx context.Context, s Spec) (Result, time.Time, time.Time, error) {
	tmp, err := os.MkdirTemp("", "bench-zrk-*")
	if err != nil {
		return Result{}, time.Time{}, time.Time{}, err
	}
	defer os.RemoveAll(tmp)
	scriptPath := filepath.Join(tmp, "workload.lua")
	reportPath := filepath.Join(tmp, "summary.json")
	seriesPath := filepath.Join(tmp, "timeseries.ndjson")
	hdrPath := filepath.Join(tmp, "latency.hgrm")
	if err := os.WriteFile(scriptPath, []byte(BuildScript(s.Script)), 0o600); err != nil {
		return Result{}, time.Time{}, time.Time{}, err
	}
	args, err := s.Args(scriptPath, reportPath, seriesPath, hdrPath)
	if err != nil {
		return Result{}, time.Time{}, time.Time{}, err
	}
	name := s.Bin
	if name == "" {
		return Result{}, time.Time{}, time.Time{}, fmt.Errorf("zrk binary path is empty")
	}
	if s.Cpuset != "" {
		name, args = "taskset", append([]string{"-c", s.Cpuset, s.Bin}, args...)
	}
	cctx, cancel := context.WithTimeout(ctx, time.Duration(s.DurationSec+90)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	var console bytes.Buffer
	cmd.Stdout, cmd.Stderr = &console, &console
	start := time.Now()
	runErr := cmd.Run()
	end := time.Now()
	cpu := 0.0
	if ps := cmd.ProcessState; ps != nil {
		cpu = (ps.UserTime() + ps.SystemTime()).Seconds()
	}
	if runErr != nil {
		return Result{Raw: console.String()}, start, end, fmt.Errorf("zrk failed: %w: %s", runErr, tail(console.String(), 800))
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		return Result{Raw: console.String()}, start, end, fmt.Errorf("zrk did not produce its JSON summary at %s: %w; output: %s", reportPath, err, tail(console.String(), 400))
	}
	res, err := ParseSummary(data, !s.Closed)
	if err != nil {
		return Result{Raw: string(data) + "\n" + console.String()}, start, end, err
	}
	hdr, hdrErr := os.ReadFile(hdrPath)
	if hdrErr == nil {
		res.P95 = ParseHDRP95(hdr)
	}
	res.CPUSeconds = cpu
	var raw strings.Builder
	raw.WriteString("=== ZRK SUMMARY JSON ===\n")
	raw.Write(data)
	raw.WriteString("\n=== ZRK TIME SERIES NDJSON ===\n")
	if series, readErr := os.ReadFile(seriesPath); readErr == nil {
		raw.Write(series)
	}
	raw.WriteString("\n=== ZRK HDRHISTOGRAM PERCENTILE FILE ===\n")
	if hdrErr == nil {
		raw.Write(hdr)
	}
	raw.WriteString("\n=== ZRK CONSOLE ===\n")
	raw.WriteString(console.String())
	res.Raw = raw.String()
	return res, start, end, nil
}

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}
