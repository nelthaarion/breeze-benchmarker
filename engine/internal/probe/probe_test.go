package probe

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"benchplatform/internal/spec"
)

func ep(id string) spec.Endpoint {
	for _, e := range spec.Catalog() {
		if e.ID == id {
			return e
		}
	}
	panic(id)
}

func honest(headersSeen *atomic.Value) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /route/{id}", func(w http.ResponseWriter, r *http.Request) {
		if headersSeen != nil {
			headersSeen.Store(r.Header.Clone())
		}
		id, _ := strconv.Atoi(r.PathValue("id"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int{"id": id})
	})
	mux.HandleFunc("POST /json", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name   string `json:"name"`
			Values []int  `json:"values"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		sum := 0
		for _, v := range in.Values {
			sum += v
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"name": in.Name, "count": len(in.Values), "sum": sum})
	})
	return mux
}

func addr(s *httptest.Server) string { return strings.TrimPrefix(s.URL, "http://") }

func TestProbeTrafficLooksLikeZrk(t *testing.T) {
	var seen atomic.Value
	srv := httptest.NewServer(honest(&seen))
	defer srv.Close()
	c := New(addr(srv))
	defer c.Close()
	g := spec.NewGen(1, spec.Params{}, "t")
	if r := Conform(c, ep("route"), g, 5); !r.OK {
		t.Fatalf("%+v", r)
	}
	h := seen.Load().(http.Header)
	for _, forbidden := range []string{"User-Agent", "Accept", "Accept-Encoding", "Connection"} {
		if h.Get(forbidden) != "" {
			t.Errorf("probe sent %s=%q; Zrk sends none, so probes would be recognisable", forbidden, h.Get(forbidden))
		}
	}
}

func TestKeepAliveAndBodies(t *testing.T) {
	srv := httptest.NewServer(honest(nil))
	defer srv.Close()
	c := New(addr(srv))
	defer c.Close()
	g := spec.NewGen(2, spec.Params{PayloadValues: 20}, "t")
	if r := Conform(c, ep("json_post"), g, 10); !r.OK || r.Cases != 10 {
		t.Fatalf("%+v", r)
	}
}

func TestConformCatchesWrongAnswers(t *testing.T) {
	cheat := http.NewServeMux()
	cheat.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":1}`) // canned
	})
	srv := httptest.NewServer(cheat)
	defer srv.Close()
	c := New(addr(srv))
	defer c.Close()
	r := Conform(c, ep("route"), spec.NewGen(3, spec.Params{}, "t"), 20)
	if r.OK || r.Failures < 19 || len(r.Examples) != 3 {
		t.Fatalf("canned answers must fail: %+v", r)
	}
}

func TestUnknownRoutes(t *testing.T) {
	good := httptest.NewServer(honest(nil))
	defer good.Close()
	c := New(addr(good))
	if chk := UnknownRoutes(c, spec.SuiteFramework, spec.NewGen(1, spec.Params{}, "t")); !chk.OK {
		t.Fatalf("honest mux should pass: %+v", chk)
	}
	c.Close()

	catchAll := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer catchAll.Close()
	c2 := New(addr(catchAll))
	defer c2.Close()
	if chk := UnknownRoutes(c2, spec.SuiteFramework, spec.NewGen(1, spec.Params{}, "t")); chk.OK || !strings.Contains(chk.Detail, "must be 404 or 405") {
		t.Fatalf("catch-all handler must fail: %+v", chk)
	}
}

func TestRunLoopCountsFailuresSeparately(t *testing.T) {
	var n atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /route/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		if n.Add(1)%2 == 0 {
			id++ // every second answer is wrong
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int{"id": id})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	st, sent := RunLoop(ctx, addr(srv), ep("route"), spec.NewGen(4, spec.Params{}, "t"), 50)
	if st.Total < 10 || st.Failed < 4 || st.Failed > st.Total || int64(len(sent)) != st.Total || st.TransportErrors != 0 {
		t.Fatalf("%+v sent=%d", st, len(sent))
	}
	if z, _ := RunLoop(context.Background(), "x", ep("route"), nil, 0); z.Total != 0 {
		t.Fatal("rate 0 must be a no-op")
	}
}
