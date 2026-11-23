package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// referenceServer is a minimal correct implementation of the framework suite.
func referenceServer() *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /plaintext", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "Hello, World!")
	})
	mux.HandleFunc("GET /json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"message": "Hello, World!"})
	})
	mux.HandleFunc("GET /query", func(w http.ResponseWriter, r *http.Request) {
		age, _ := strconv.Atoi(r.URL.Query().Get("age"))
		writeJSON(w, map[string]any{"name": r.URL.Query().Get("name"), "age": age})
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
	mux.HandleFunc("GET /large-json", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		seed, _ := strconv.Atoi(r.URL.Query().Get("seed"))
		items := make([]map[string]any, n)
		for i := range items {
			items[i] = map[string]any{"id": i, "name": fmt.Sprintf("item-%d", i), "value": seed + 2*i, "tags": []string{"a", "b", "c"}}
		}
		writeJSON(w, items)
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
	g := NewGen(42, Params{PayloadValues: 50, LargeItems: 200}, "t")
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
	g := NewGen(7, Params{PayloadValues: 10, LargeItems: 10}, "t")
	h := http.Header{"Content-Type": []string{"application/json"}}
	canned := map[string]string{
		"query":     `{"name":"canned","age":1}`,
		"route":     `{"id":1}`,
		"json_post": `{"name":"alice","count":10,"sum":45}`,
		"headers":   `{"id":"1","name":"bench"}`,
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
