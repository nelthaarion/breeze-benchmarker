package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// referenceServer is a minimal correct implementation of the framework suite. The cached routes
// are implemented the way the contract means them: the plaintext payload is a package-level
// string prepared before the server starts, and /cached-query keeps the serialized response of
// each (name, age) pair in a bounded in-memory map. computeQuery is the "underlying computation"
// (parameter parsing + JSON serialization) the cache exists to skip; cachedQueryComputations
// counts its executions so tests can prove cache hits do not recompute.
var cachedQueryComputations atomic.Int64

var cachedPlaintext = "Hello, World!"

func computeQuery(q url.Values) []byte {
	cachedQueryComputations.Add(1)
	age, _ := strconv.Atoi(q.Get("age"))
	b, _ := json.Marshal(map[string]any{"name": q.Get("name"), "age": age})
	return b
}

var (
	queryCacheMu sync.Mutex
	queryCache   = map[[2]string][]byte{}
)

func cachedQueryLookup(name, age string) ([]byte, bool) {
	queryCacheMu.Lock()
	defer queryCacheMu.Unlock()
	b, ok := queryCache[[2]string{name, age}]
	return b, ok
}

func cachedQueryStore(name, age string, body []byte) {
	queryCacheMu.Lock()
	defer queryCacheMu.Unlock()
	if len(queryCache) >= 4096 { // bounded: evict one arbitrary entry when full
		for k := range queryCache {
			delete(queryCache, k)
			break
		}
	}
	queryCache[[2]string{name, age}] = body
}

func referenceServer() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /plaintext", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "Hello, World!")
	})
	mux.HandleFunc("GET /cached-plaintext", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, cachedPlaintext)
	})
	mux.HandleFunc("GET /json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"message": "Hello, World!"})
	})
	mux.HandleFunc("GET /query", func(w http.ResponseWriter, r *http.Request) {
		age, _ := strconv.Atoi(r.URL.Query().Get("age"))
		writeJSON(w, map[string]any{"name": r.URL.Query().Get("name"), "age": age})
	})
	mux.HandleFunc("GET /cached-query", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		name, age := q.Get("name"), q.Get("age")
		if body, ok := cachedQueryLookup(name, age); ok {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
			return
		}
		body := computeQuery(q)
		cachedQueryStore(name, age, body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	})
	mux.HandleFunc("GET /route/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		writeJSON(w, map[string]int{"id": id})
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
		writeJSON(w, map[string]any{"name": in.Name, "count": len(in.Values), "sum": sum})
	})
	mux.HandleFunc("GET /headers", func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Bench-Id")
		w.Header().Set("X-Echo-Id", id)
		writeJSON(w, map[string]string{"id": id, "name": r.Header.Get("X-Bench-Name")})
	})
	return httptest.NewServer(mux)
}

func do(t *testing.T, base string, rq Request) Response {
	t.Helper()
	req, err := http.NewRequest(rq.Method, base+rq.Path, bytes.NewReader(rq.Body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range rq.Header {
		req.Header[k] = v
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return Response{Status: resp.StatusCode, Header: resp.Header, Body: b}
}

func TestFrameworkContractAgainstReferenceServer(t *testing.T) {
	srv := referenceServer()
	defer srv.Close()
	g := NewGen(42, Params{PayloadValues: 50}, "t")
	for _, ep := range BySuite(SuiteFramework, nil) {
		for i := 0; i < 20; i++ {
			c := ep.New(g)
			if err := c.Check(do(t, srv.URL, c.Req)); err != nil {
				t.Errorf("%s case %d (%s): %v", ep.ID, i, c.Req.Path, err)
			}
		}
	}
}

func TestInputsAreRandomButReproducible(t *testing.T) {
	ep, _ := func() (Endpoint, bool) {
		for _, e := range Catalog() {
			if e.ID == "route" {
				return e, true
			}
		}
		return Endpoint{}, false
	}()
	a, b := NewGen(1, Params{}, "x"), NewGen(1, Params{}, "x")
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		pa, pb := ep.New(a).Req.Path, ep.New(b).Req.Path
		if pa != pb {
			t.Fatalf("same seed must give the same sequence: %s vs %s", pa, pb)
		}
		seen[pa] = true
	}
	if len(seen) < 99 {
		t.Fatalf("route ids should practically never repeat, got %d distinct of 100", len(seen))
	}
}

func TestCheckersRejectCannedAnswers(t *testing.T) {
	g := NewGen(7, Params{PayloadValues: 10}, "t")
	h := http.Header{"Content-Type": []string{"application/json"}}
	canned := map[string]string{
		"query":        `{"name":"canned","age":1}`,
		"cached_query": `{"name":"canned","age":1}`,
		"route":        `{"id":1}`,
		"json_post":    `{"name":"alice","count":10,"sum":45}`,
		"headers":      `{"id":"1","name":"bench"}`,
	}
	for id, body := range canned {
		var ep Endpoint
		for _, e := range Catalog() {
			if e.ID == id {
				ep = e
			}
		}
		if err := ep.New(g).Check(Response{Status: 200, Header: h, Body: []byte(body)}); err == nil {
			t.Errorf("%s: a canned response must not satisfy a random request", id)
		}
	}
}

func TestORMCheckers(t *testing.T) {
	byID := map[string]Endpoint{}
	for _, e := range Catalog() {
		byID[e.ID] = e
	}
	h := http.Header{"Content-Type": []string{"application/json"}}
	g := NewGen(3, Params{}, "t")

	c := byID["orm_single"].New(g)
	var id int
	_, _ = fmt.Sscanf(c.Req.Path, "/orm/single?id=%d", &id)
	good := fmt.Sprintf(`{"id":%d,"name":"User %d","email":"user%d@example.com","country":%q,"age":%d}`, id, id, id, countries[id%5], 18+id%60)
	if err := c.Check(Response{Status: 200, Header: h, Body: []byte(good)}); err != nil {
		t.Errorf("valid user rejected: %v", err)
	}
	if err := c.Check(Response{Status: 200, Header: h, Body: []byte(`{"id":1,"name":"User 1"}`)}); err == nil {
		t.Error("wrong user accepted")
	}
	if err := byID["orm_delete"].New(g).Check(Response{Status: 200, Header: h, Body: []byte(`{"deleted":0}`)}); err == nil {
		t.Error("delete that removed nothing accepted")
	}
	if err := byID["orm_insert"].New(g).Check(Response{Status: 201, Header: h, Body: []byte(`{"id":5}`)}); err == nil {
		t.Error("insert returning a seeded id accepted")
	}
	if err := byID["orm_bulk_insert"].New(g).Check(Response{Status: 201, Header: h, Body: []byte(`{"inserted":10}`)}); err != nil {
		t.Error(err)
	}
	// unique e-mails: two inserts never share an address
	a, b := byID["orm_insert"].New(g), byID["orm_insert"].New(g)
	if bytes.Equal(a.Req.Body, b.Req.Body) {
		t.Error("insert bodies must be unique")
	}
}

func TestCatalogShape(t *testing.T) {
	if len(Catalog()) != 16 || len(BySuite(SuiteFramework, nil)) != 8 || len(BySuite(SuiteORM, nil)) != 8 {
		t.Fatalf("expected 8+8 endpoints, got %d", len(Catalog()))
	}
	if got := BySuite(SuiteORM, []string{"orm_single"}); len(got) != 1 {
		t.Fatalf("filter failed: %v", got)
	}
	if !ValidID("json_post") || ValidID("nope") {
		t.Error("ValidID wrong")
	}
}

// TestCachedQuerySkipsComputationOnHits is the instrumentation the contract asks for: the reference
// implementation counts how often the underlying query computation (parsing + serialization) runs.
// Requests repeated with the same (name, age) key must be served from the cache without computing
// again; random keys must compute exactly once each and still answer correctly.
func TestCachedQuerySkipsComputationOnHits(t *testing.T) {
	queryCacheMu.Lock()
	for k := range queryCache {
		delete(queryCache, k)
	}
	queryCacheMu.Unlock()
	cachedQueryComputations.Store(0)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cached-query" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		name, age := q.Get("name"), q.Get("age")
		if body, ok := cachedQueryLookup(name, age); ok {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
			return
		}
		body := computeQuery(q)
		cachedQueryStore(name, age, body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	g := NewGen(11, Params{}, "t")
	byID := map[string]Endpoint{}
	for _, e := range Catalog() {
		byID[e.ID] = e
	}

	// The zrk workload shape: a small pool of keys, requested many times over.
	const poolSize = 64
	cases := make([]Case, poolSize)
	for i := range cases {
		cases[i] = byID["cached_query"].New(g)
	}
	for round := 0; round < 10; round++ {
		for _, c := range cases {
			if err := c.Check(do(t, srv.URL, c.Req)); err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
	}
	if got := cachedQueryComputations.Load(); got != poolSize {
		t.Fatalf("%d pool keys requested 10x each must compute exactly once per key, got %d computations", poolSize, got)
	}

	// Random audit keys still compute (exactly once) and answer correctly.
	for i := 0; i < 20; i++ {
		c := byID["cached_query"].New(g)
		if err := c.Check(do(t, srv.URL, c.Req)); err != nil {
			t.Fatalf("random case %d: %v", i, err)
		}
	}
	if got := cachedQueryComputations.Load(); got != poolSize+20 {
		t.Fatalf("expected exactly one computation per distinct key (%d), got %d", poolSize+20, got)
	}
}
