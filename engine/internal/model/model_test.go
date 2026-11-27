package model

import "testing"

func TestNormalizeDefaultsToPartialModeAndScalesThreads(t *testing.T) {
	var c RunConfig
	if err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	if c.Mode != ModePartial {
		t.Fatalf("mode = %q, want partial", c.Mode)
	}
	if c.Threads < 2 || c.Threads > 16 {
		t.Fatalf("threads = %d, want 2..16", c.Threads)
	}
	if c.DurationSec != 10 {
		t.Fatalf("default duration = %d, want 10", c.DurationSec)
	}
	wantConnections := []int{128, 256, 512}
	if len(c.Connections) != len(wantConnections) {
		t.Fatalf("default connections = %v, want %v", c.Connections, wantConnections)
	}
	for i := range wantConnections {
		if c.Connections[i] != wantConnections[i] {
			t.Fatalf("default connections = %v, want %v", c.Connections, wantConnections)
		}
	}
	full := RunConfig{Mode: ModeFull}
	if err := full.Normalize(); err != nil || full.Mode != ModeFull {
		t.Fatalf("full mode: %v %q", err, full.Mode)
	}
	bad := RunConfig{Mode: "sometimes"}
	if bad.Normalize() == nil {
		t.Fatal("unknown mode must be rejected")
	}
}

func TestZrkThreadsAreIndependentFromConnectionCount(t *testing.T) {
	c := RunConfig{Connections: []int{2}}
	if err := c.Normalize(); err != nil {
		t.Fatal(err)
	}
	if c.Threads != AutoThreads() {
		t.Fatalf("threads = %d, want AutoThreads()=%d", c.Threads, AutoThreads())
	}
	explicit := RunConfig{Threads: 4, Connections: []int{2}}
	if err := explicit.Normalize(); err != nil {
		t.Fatalf("Zrk supports OS thread count independent of connection count: %v", err)
	}
}

func TestDurationIsBounded(t *testing.T) {
	for _, d := range []int{9, 601} {
		c := RunConfig{DurationSec: d}
		if c.Normalize() == nil {
			t.Errorf("duration %d must be rejected", d)
		}
	}
	minimum := RunConfig{DurationSec: 10}
	if err := minimum.Normalize(); err != nil {
		t.Fatalf("10-second measurement duration must be accepted: %v", err)
	}
}

func TestEnvironmentSignature(t *testing.T) {
	a := &Environment{CPUModel: "cpu", LogicalCPUs: 8, MemTotalMB: 16000, PostgresVersion: "18.0"}
	b := *a
	b.PostgresVersion = "18.1"
	b.Kernel = "6.1" // not part of the signature
	if a.Signature(false) != b.Signature(false) {
		t.Fatal("frameworks never touch PostgreSQL: its version must not matter")
	}
	if a.Signature(true) == b.Signature(true) {
		t.Fatal("ORM results depend on the PostgreSQL version")
	}
	b.LogicalCPUs = 16
	if a.Signature(false) == b.Signature(false) {
		t.Fatal("another core count is another machine")
	}
	var none *Environment
	if none.Signature(true) != "" {
		t.Fatal("unknown environment has no signature")
	}
}

func TestConnectionCountsNeedNotDivideZrkThreads(t *testing.T) {
	c := RunConfig{Threads: 6, Connections: []int{64, 100, 257}}
	if err := c.Normalize(); err != nil {
		t.Fatalf("Zrk -t and -c are independent: %v", err)
	}
}
