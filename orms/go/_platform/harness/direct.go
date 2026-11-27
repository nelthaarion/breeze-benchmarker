package harness

// The direct driver is a control-plane endpoint, not a per-operation HTTP benchmark.
// It invokes Store methods in-process with a fixed number of workers. Input generation,
// histogram accounting and control-response serialization are outside operation latency.
import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

const histogramBuckets = 2048

var histogramLog = math.Log(1.01)

type directCommand struct {
	Endpoint    string `json:"endpoint"`
	DurationMS  int    `json:"duration_ms"`
	Concurrency int    `json:"concurrency"`
	Rate        int    `json:"rate"`
	Seed        uint32 `json:"seed"`
	Nonce       string `json:"nonce"`
	ScratchRows int    `json:"scratch_rows"`
}

type directSummary struct {
	Driver     string  `json:"driver"`
	StartNS    int64   `json:"start_ns"`
	EndNS      int64   `json:"end_ns"`
	DurationUS int64   `json:"duration_us"`
	Operations int64   `json:"operations"`
	Errors     int64   `json:"errors"`
	MeanUS     float64 `json:"mean_us"`
	P50        float64 `json:"p50_us"`
	P90        float64 `json:"p90_us"`
	P95        float64 `json:"p95_us"`
	P99        float64 `json:"p99_us"`
	RateRatio  float64 `json:"rate_ratio"`
	MaxLagUS   float64 `json:"max_lag_us"`
	FirstError string  `json:"first_error,omitempty"`
}

type directCounts struct {
	hist        [histogramBuckets]int64
	ops, errors int64
	sum, lag    float64
	first       string
}

func (h *directCounts) record(us float64) {
	b := 0
	if us > 1 {
		b = int(math.Ceil(math.Log(us) / histogramLog))
	}
	if b >= histogramBuckets {
		b = histogramBuckets - 1
	}
	h.hist[b]++
	h.sum += us
}
func (h *directCounts) percentile(p float64) float64 {
	n := h.ops - h.errors
	if n <= 0 {
		return 0
	}
	rank := int64(math.Ceil(p * float64(n)))
	var count int64
	for b, c := range h.hist {
		count += c
		if count >= rank {
			return math.Pow(1.01, float64(b))
		}
	}
	return 0
}

// xorshift32 and seed mixing match the Node driver, including uint32 overflow.
func directRandom(seed uint32, seq uint32) func(uint32) uint32 {
	x := seed ^ ((seq + 1) * 2654435761)
	if x == 0 {
		x = 1
	}
	return func(n uint32) uint32 { x ^= x << 13; x ^= x >> 17; x ^= x << 5; return x % n }
}

func directOperation(st Store, c directCommand, seq int64) (func(context.Context) error, error) {
	rnd := directRandom(c.Seed, uint32(seq))
	id := 1 + int(rnd(10000))
	countries := []string{"NL", "US", "DE", "FR", "GB"}
	switch c.Endpoint {
	case "orm_single":
		return func(ctx context.Context) error {
			u, e := st.Single(ctx, id)
			if e == nil && (u.ID != id || u.Name != fmt.Sprintf("User %d", id) || u.Email != fmt.Sprintf("user%d@example.com", id) || u.Country != countries[id%5] || u.Age != 18+id%60) {
				e = fmt.Errorf("single returned incorrect user")
			}
			return e
		}, nil
	case "orm_multiple":
		off := 1 + int(rnd(9979))
		return func(ctx context.Context) error {
			us, e := st.Multiple(ctx, 20, off)
			if e == nil {
				if len(us) != 20 {
					return fmt.Errorf("multiple returned %d users", len(us))
				}
				for n, u := range us {
					if u.ID != off+n+1 {
						return fmt.Errorf("multiple ordering mismatch")
					}
				}
			}
			return e
		}, nil
	case "orm_complex":
		country := countries[rnd(5)]
		views := 800 + int(rnd(151))
		return func(ctx context.Context) error {
			rows, e := st.Complex(ctx, country, views)
			if e == nil && len(rows) != 20 {
				return fmt.Errorf("complex returned %d rows", len(rows))
			}
			return e
		}, nil
	case "orm_relations":
		return func(ctx context.Context) error {
			u, e := st.Relations(ctx, id)
			if e == nil && (u.ID != id || len(u.Posts) != 10) {
				return fmt.Errorf("relations shape mismatch")
			}
			return e
		}, nil
	case "orm_insert", "orm_bulk_insert":
		n := 1
		if c.Endpoint == "orm_bulk_insert" {
			n = 10
		}
		us := make([]NewUser, n)
		for j := range us {
			us[j] = NewUser{Name: fmt.Sprintf("bench-%d", seq), Email: fmt.Sprintf("%s-%d-%d@example.com", c.Nonce, seq, j), Country: countries[rnd(5)], Age: 18 + int(rnd(60))}
		}
		if n == 1 {
			return func(ctx context.Context) error {
				id, e := st.Insert(ctx, us[0])
				if e == nil && id <= 10000 {
					return fmt.Errorf("insert did not return a new id")
				}
				return e
			}, nil
		}
		return func(ctx context.Context) error {
			n, e := st.BulkInsert(ctx, us)
			if e == nil && n != 10 {
				return fmt.Errorf("bulk insert affected %d rows", n)
			}
			return e
		}, nil
	case "orm_update":
		return func(ctx context.Context) error {
			n, e := st.Update(ctx, id)
			if e == nil && n != 10 {
				return fmt.Errorf("update affected %d rows", n)
			}
			return e
		}, nil
	case "orm_delete":
		if seq >= int64(c.ScratchRows) {
			return nil, fmt.Errorf("scratch rows exhausted; refusing to reuse deleted ids")
		}
		return func(ctx context.Context) error {
			n, e := st.Delete(ctx, int(seq)+1)
			if e == nil && n != 1 {
				return fmt.Errorf("delete affected %d rows", n)
			}
			return e
		}, nil
	}
	return nil, fmt.Errorf("unknown direct endpoint %q", c.Endpoint)
}

func runDirect(ctx context.Context, st Store, c directCommand) (directSummary, error) {
	if c.DurationMS < 1 || c.DurationMS > 600000 || c.Concurrency < 1 || c.Concurrency > 1024 || c.Rate < 0 || c.Rate > 10000000 || len(c.Nonce) > 100 {
		return directSummary{}, fmt.Errorf("invalid direct benchmark settings")
	}
	if _, e := directOperation(st, c, 0); e != nil {
		return directSummary{}, e
	}
	start := time.Now()
	deadline := start.Add(time.Duration(c.DurationMS) * time.Millisecond)
	var ticket atomic.Int64
	var wg sync.WaitGroup
	workers := make([]directCounts, c.Concurrency)
	for worker := range workers {
		wg.Add(1)
		go func(h *directCounts) {
			defer wg.Done()
			for {
				if ctx.Err() != nil || !time.Now().Before(deadline) {
					return
				}
				seq := ticket.Add(1) - 1
				due := time.Now()
				if c.Rate > 0 {
					due = start.Add(time.Duration(float64(seq) * 1e9 / float64(c.Rate)))
					if !due.Before(deadline) {
						return
					}
					if wait := time.Until(due); wait > 0 {
						timer := time.NewTimer(wait)
						select {
						case <-ctx.Done():
							timer.Stop()
							return
						case <-timer.C:
						}
					}
				}
				if !time.Now().Before(deadline) {
					return
				}
				op, e := directOperation(st, c, seq)
				if e != nil {
					h.ops++
					h.errors++
					if h.first == "" {
						h.first = e.Error()
					}
					return
				}
				t := time.Now()
				if c.Rate == 0 {
					due = t
				}
				h.lag = math.Max(h.lag, float64(t.Sub(due).Nanoseconds())/1000)
				e = op(ctx)
				us := float64(time.Since(due).Nanoseconds()) / 1000
				h.ops++
				if e != nil {
					h.errors++
					if h.first == "" {
						h.first = e.Error()
					}
				} else {
					h.record(us)
				}
			}
		}(&workers[worker])
	}
	wg.Wait()
	end := time.Now()
	if ctx.Err() != nil {
		return directSummary{}, ctx.Err()
	}
	var total directCounts
	for _, h := range workers {
		total.ops += h.ops
		total.errors += h.errors
		total.sum += h.sum
		total.lag = math.Max(total.lag, h.lag)
		if total.first == "" {
			total.first = h.first
		}
		for b, n := range h.hist {
			total.hist[b] += n
		}
	}
	r := directSummary{Driver: "orm-direct-v1", StartNS: start.UnixNano(), EndNS: end.UnixNano(), DurationUS: end.Sub(start).Microseconds(), Operations: total.ops, Errors: total.errors, MaxLagUS: total.lag, FirstError: total.first}
	if n := total.ops - total.errors; n > 0 {
		r.MeanUS = total.sum / float64(n)
	}
	r.P50 = total.percentile(.5)
	r.P90 = total.percentile(.9)
	r.P95 = total.percentile(.95)
	r.P99 = total.percentile(.99)
	r.RateRatio = 1
	if c.Rate > 0 {
		r.RateRatio = float64(total.ops) / (float64(c.Rate) * float64(c.DurationMS) / 1000)
	}
	return r, nil
}

func directHandler(st Store) http.HandlerFunc {
	var busy sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		if !busy.TryLock() {
			http.Error(w, "direct run already active", 409)
			return
		}
		defer busy.Unlock()
		var c directCommand
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if e := dec.Decode(&c); e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		result, e := runDirect(r.Context(), st, c)
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
		writeJSON(w, 200, result)
	}
}
