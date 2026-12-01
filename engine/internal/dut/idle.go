package dut

import (
	"context"
	"errors"
	"fmt"
	"time"

	"benchplatform/internal/energy"
)

// MeasureIdle measures one idle window on the DUT: it reads the counters, waits, and reads them
// again. The system under test and every dependency it needs stay RUNNING throughout - the window
// measures the machine's draw with the service up and warm but unloaded, which is exactly what has
// to be subtracted from a loaded window.
//
// `when` is "before" or "after" and only labels the window.
func MeasureIdle(ctx context.Context, src Source, d time.Duration, t Targets, when string) (energy.IdleWindow, error) {
	info, err := src.Host(ctx)
	if err != nil {
		return energy.IdleWindow{}, err
	}
	if !info.RAPLAvailable {
		return energy.IdleWindow{}, errors.New("no hardware energy counters on the DUT: " + info.RAPLReason)
	}
	a, err := src.Sample(ctx, t)
	if err != nil {
		return energy.IdleWindow{}, err
	}
	if a.Energy == nil {
		return energy.IdleWindow{}, fmt.Errorf("DUT energy counters unreadable: %s", a.EnergyErr)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return energy.IdleWindow{}, ctx.Err()
	case <-timer.C:
	}
	b, err := src.Sample(ctx, t)
	if err != nil {
		return energy.IdleWindow{}, err
	}
	if b.Energy == nil {
		return energy.IdleWindow{}, fmt.Errorf("DUT energy counters unreadable: %s", b.EnergyErr)
	}
	delta, err := EnergyDelta(info, a, b)
	if err != nil {
		return energy.IdleWindow{}, err
	}
	w := energy.IdleWindow{Seconds: delta.Seconds, PackageJ: delta.PackageJ, When: when}
	// A window whose host CPU counters could not be read must not pass the "the machine is idle"
	// gate: an unread /proc/stat is not a quiet machine. Fail the window instead. (A counter that
	// does not advance is left at zero: some virtualised /proc/stat files are static, and the
	// stability gate already judges the window on the power it measured.)
	if a.HostBusyErr != "" || b.HostBusyErr != "" {
		why := a.HostBusyErr
		if why == "" {
			why = b.HostBusyErr
		}
		return w, fmt.Errorf("the DUT's CPU-busy counters are unreadable: %s", why)
	}
	if a.HostBusySeconds > 0 && b.HostBusySeconds >= a.HostBusySeconds {
		w.HostBusy = b.HostBusySeconds - a.HostBusySeconds
	}
	if w.Seconds <= 0 {
		return w, errors.New("the idle window has no measurable duration")
	}
	if w.PackageJ <= 0 {
		return w, errors.New("the RAPL package counters did not advance during the idle window")
	}
	return w, nil
}

// MeasureIdleSeries measures n consecutive idle windows, discarding none: an unstable series must
// be visible to the stability gate rather than hidden by picking the best window.
func MeasureIdleSeries(ctx context.Context, src Source, n int, d time.Duration, t Targets, when string) ([]energy.IdleWindow, error) {
	var out []energy.IdleWindow
	for i := 0; i < n; i++ {
		w, err := MeasureIdle(ctx, src, d, t, when)
		if err != nil {
			return out, err
		}
		out = append(out, w)
	}
	return out, nil
}
