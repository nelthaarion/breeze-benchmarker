package dut

import (
	"testing"
	"time"
)

func TestAlignRemoteSampleMapsDUTWallIntoOrchestratorClock(t *testing.T) {
	t1 := time.Unix(1_800_000_000, 0)
	t4 := t1.Add(20 * time.Millisecond)
	s := Sample{
		Wall:          t1.Add(160 * time.Millisecond),
		AgentRecvWall: t1.Add(159 * time.Millisecond),
		AgentSendWall: t1.Add(161 * time.Millisecond),
	}
	if err := alignRemoteSample(&s, t1, t4); err != nil {
		t.Fatal(err)
	}
	if got, want := s.Wall.Sub(t1), 10*time.Millisecond; got != want {
		t.Fatalf("aligned sample wall = %s, want %s", got, want)
	}
	if got, want := time.Duration(s.ClockOffsetNS), 150*time.Millisecond; got != want {
		t.Fatalf("clock offset = %s, want %s", got, want)
	}
	if time.Duration(s.ClockUncertaintyNS) > MaxClockUncertainty {
		t.Fatalf("uncertainty %s exceeds limit %s", time.Duration(s.ClockUncertaintyNS), MaxClockUncertainty)
	}
}

func TestAlignRemoteSampleRejectsHighNetworkUncertainty(t *testing.T) {
	t1 := time.Unix(1_800_000_000, 0)
	t4 := t1.Add(100 * time.Millisecond)
	s := Sample{
		Wall:          t1.Add(200 * time.Millisecond),
		AgentRecvWall: t1.Add(150 * time.Millisecond),
		AgentSendWall: t1.Add(152 * time.Millisecond),
	}
	if err := alignRemoteSample(&s, t1, t4); err == nil {
		t.Fatal("expected high clock uncertainty to be rejected")
	}
}

func TestAlignRemoteSampleRejectsMissingTimestamps(t *testing.T) {
	t1 := time.Unix(1_800_000_000, 0)
	if err := alignRemoteSample(&Sample{}, t1, t1.Add(time.Millisecond)); err == nil {
		t.Fatal("expected missing agent timestamps to be rejected")
	}
}
