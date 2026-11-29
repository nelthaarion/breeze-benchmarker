package harness

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

type fakeStore struct {
	mu  sync.Mutex
	ids map[int]bool
}

func (f *fakeStore) Single(ctx context.Context, id int) (User, error) {
	return User{ID: id, Name: fmt.Sprintf("User %d", id), Email: fmt.Sprintf("user%d@example.com", id), Country: []string{"NL", "US", "DE", "FR", "GB"}[id%5], Age: 18 + id%60}, nil
}
func (f *fakeStore) Multiple(ctx context.Context, n, off int) ([]User, error) {
	us := make([]User, n)
	for i := range us {
		us[i].ID = off + i + 1
	}
	return us, nil
}
func (f *fakeStore) Complex(context.Context, string, int) ([]ComplexRow, error) {
	return make([]ComplexRow, 20), nil
}
func (f *fakeStore) Insert(context.Context, NewUser) (int, error)            { return 10001, nil }
func (f *fakeStore) BulkInsert(_ context.Context, us []NewUser) (int, error) { return len(us), nil }
func (f *fakeStore) Update(context.Context, int) (int64, error)              { return 10, nil }
func (f *fakeStore) Delete(_ context.Context, id int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ids[id] {
		return 0, fmt.Errorf("duplicate delete")
	}
	f.ids[id] = true
	return 1, nil
}
func (f *fakeStore) Relations(_ context.Context, id int) (UserWithPosts, error) {
	return UserWithPosts{User: User{ID: id}, Posts: make([]Post, 10)}, nil
}
func TestDirectOperations(t *testing.T) {
	for _, ep := range []string{"orm_single", "orm_multiple", "orm_complex", "orm_relations", "orm_insert", "orm_bulk_insert", "orm_update", "orm_delete"} {
		t.Run(ep, func(t *testing.T) {
			f := &fakeStore{ids: map[int]bool{}}
			c := directCommand{Endpoint: ep, DurationMS: 60, Concurrency: 4, Rate: 100, RateEnd: 5000, Seed: 42, Nonce: "test", ScratchRows: 1000}
			r, e := runDirect(context.Background(), f, c)
			if e != nil {
				t.Fatal(e)
			}
			if r.Errors != 0 || r.Operations < 5 || r.LatencySamples != r.Operations || r.P50 <= 0 || r.P90 < r.P50 || r.P95 < r.P90 || r.P99 < r.P95 || r.P999 < r.P99 || r.LatencyHistogram == "" {
				t.Fatalf("bad result: %+v", r)
			}
		})
	}
}
func TestDeleteExhaustion(t *testing.T) {
	r, e := runDirect(context.Background(), &fakeStore{ids: map[int]bool{}}, directCommand{Endpoint: "orm_delete", DurationMS: 10, Concurrency: 2, ScratchRows: 2})
	if e != nil {
		t.Fatal(e)
	}
	if r.Errors == 0 || r.FirstError == "" {
		t.Fatalf("must reject exhausted scratch ids: %+v", r)
	}
}
func TestDirectCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := runDirect(ctx, &fakeStore{}, directCommand{Endpoint: "orm_single", DurationMS: 100, Concurrency: 1}); e == nil {
		t.Fatal("must propagate cancellation")
	}
}
func TestRandomVector(t *testing.T) {
	r := directRandom(42, 7)
	want := []uint32{5221, 3230, 3788}
	for _, w := range want {
		if got := r(10000); got != w {
			t.Fatalf("got %d want %d", got, w)
		}
	}
}

func TestScheduledOffsetLinearRamp(t *testing.T) {
	d := time.Minute
	if got := scheduledOffset(0, d, 100, 5000); got != 0 {
		t.Fatalf("first request offset=%s", got)
	}
	if got := scheduledOffset(1000, d, 100, 5000); got <= 0 || got >= d {
		t.Fatalf("ramp offset out of range: %s", got)
	}
	if got := scheduledOffset(1000, d, 100, 100); got != 10*time.Second {
		t.Fatalf("constant-rate compatibility: %s", got)
	}
}
