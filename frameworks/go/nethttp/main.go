package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
)

type item struct {
	ID    int      `json:"id"`
	Name  string   `json:"name"`
	Value int      `json:"value"`
	Tags  []string `json:"tags"`
}

var tags = []string{"a", "b", "c"}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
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

	mux.HandleFunc("GET /large-json", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		seed, _ := strconv.Atoi(r.URL.Query().Get("seed"))
		if n < 0 || n > 1_000_000 {
			n = 0
		}
		items := make([]item, n)
		for i := range items {
			items[i] = item{ID: i, Name: "item-" + strconv.Itoa(i), Value: seed + 2*i, Tags: tags}
		}
		writeJSON(w, items)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	_ = http.ListenAndServe(":"+port, mux)
}
