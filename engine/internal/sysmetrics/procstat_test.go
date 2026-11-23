package sysmetrics

import (
	"math"
	"testing"
)

func TestParseProcStat(t *testing.T) {
	// user nice system idle iowait irq softirq steal: busy = 100+20+50+5+15+10 = 200 ticks = 2 s
	in := "cpu  100 20 50 1000 30 5 15 10 0 0\ncpu0 50 10 25 500 15 2 7 5 0 0\n"
	got, err := parseProcStat(in)
	if err != nil || math.Abs(got-2.0) > 1e-9 {
		t.Fatalf("busy = %v, %v; idle and iowait are not work", got, err)
	}
	if _, err := parseProcStat("intr 1 2 3\n"); err == nil {
		t.Fatal("no aggregate cpu line must be an error")
	}
	if _, err := parseProcStat("cpu  1 2\n"); err == nil {
		t.Fatal("a truncated cpu line must be an error")
	}
}

func TestParseProcPidStatCountsFromTheLastParenthesis(t *testing.T) {
	// the command name has spaces and a parenthesis; utime 250 and stime 50 ticks are 3.0 s at 100 Hz
	line := "1234 (my proc) x) S 1 1234 1234 0 -1 4194304 100 0 0 0 250 50 0 0 20 0 1 0 100 1000000 100 18446744073709551615"
	got, err := parseProcPidStat(line)
	if err != nil || got != 3.0 {
		t.Fatalf("got %v, %v; want 3.0", got, err)
	}
	if _, err := parseProcPidStat("1234 no parenthesis"); err == nil {
		t.Fatal("a line without a command name is malformed")
	}
	if _, err := parseProcPidStat("1234 (x) S 1 2"); err == nil {
		t.Fatal("a short line is malformed")
	}
}
