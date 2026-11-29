package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync"
)

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// cachedPlaintext is prepared before the server starts and kept in memory for
// the life of the process; the /cached-plaintext handler only replays it.
var cachedPlaintext = "Hello, World!"

// queryKey covers every input the /cached-query response depends on: the exact
// name and the parsed age, the same two parameters /query reads.
type queryKey struct {
	name string
	age  int
}

// responseCache is a bounded, thread-safe cache of complete serialized JSON
// responses (net/http handlers run on many goroutines at once). One arbitrary
// entry is evicted when the capacity is reached, which keeps memory bounded;
// the benchmark's ~256-key working set never reaches it.
type responseCache struct {
	mu  sync.RWMutex
	m   map[queryKey][]byte
	cap int
}

var queryCache = &responseCache{m: make(map[queryKey][]byte), cap: 8192}

func (c *responseCache) get(k queryKey) ([]byte, bool) {
	c.mu.RLock()
	v, ok := c.m[k]
	c.mu.RUnlock()
	return v, ok
}

func (c *responseCache) put(k queryKey, body []byte) {
	c.mu.Lock()
	if len(c.m) >= c.cap {
		for old := range c.m { // bound the cache: drop one entry
			delete(c.m, old)
			break
		}
	}
	c.m[k] = body
	c.mu.Unlock()
}

func writeCachedJSON(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func main() {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /plaintext", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "Hello, World!")
	})

	mux.HandleFunc("GET /json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"message": "Hello, World!"})
	})

	mux.HandleFunc("GET /query", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		age, _ := strconv.Atoi(q.Get("age"))
		writeJSON(w, map[string]any{"name": q.Get("name"), "age": age})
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
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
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

	mux.HandleFunc("GET /cached-plaintext", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, cachedPlaintext)
	})

	mux.HandleFunc("GET /cached-query", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		name := q.Get("name")
		age, _ := strconv.Atoi(q.Get("age"))
		key := queryKey{name: name, age: age}
		if body, ok := queryCache.get(key); ok {
			writeCachedJSON(w, body)
			return
		}
		// Miss: build the response exactly like /query does, keep it, then replay it.
		body, _ := json.Marshal(map[string]any{"name": name, "age": age})
		queryCache.put(key, body)
		writeCachedJSON(w, body)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	_ = http.ListenAndServe(":"+port, mux)
}
