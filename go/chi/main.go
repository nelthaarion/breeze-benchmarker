package main

import (
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
)

var cachedPlaintext = []byte("Hello, World!")
var cachedQueries = map[string][]byte{"abcdefgh": []byte("abcdefgh"), "ijklmnop": []byte("ijklmnop"), "qrstuvwx": []byte("qrstuvwx")}

func main() {
	r := chi.NewRouter()
	r.Get("/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("")) })
	r.Get("/user/{id}", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(chi.URLParam(r, "id"))) })
	r.Post("/user", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("")) })
	r.Get("/bench/plaintext", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("Hello, World!")) })
	r.Post("/bench/json", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", "application/json"); io.Copy(w, r.Body) })
	r.Get("/bench/query", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.URL.Query().Get("seed"))) })
	r.Get("/bench/path/{id}", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(chi.URLParam(r, "id"))) })
	r.Get("/bench/cached/plaintext", func(w http.ResponseWriter, r *http.Request) { w.Write(cachedPlaintext) })
	r.Get("/bench/cached/query", func(w http.ResponseWriter, r *http.Request) { value, ok := cachedQueries[r.URL.Query().Get("key")]; if !ok { http.NotFound(w, r); return }; w.Write(value) })
	http.ListenAndServe(":3000", r)
}
