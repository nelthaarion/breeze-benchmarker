package main

import (
	"io"
	"net/http"
)

var cachedPlaintext = []byte("Hello, World!")
var cachedQueries = map[string][]byte{"abcdefgh": []byte("abcdefgh"), "ijklmnop": []byte("ijklmnop"), "qrstuvwx": []byte("qrstuvwx")}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("")) })
	mux.HandleFunc("GET /user/{name}", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.PathValue("name"))) })
	mux.HandleFunc("POST /user", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("")) })
	mux.HandleFunc("GET /bench/plaintext", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("Hello, World!")) })
	mux.HandleFunc("POST /bench/json", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", "application/json"); io.Copy(w, r.Body) })
	mux.HandleFunc("GET /bench/query", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.URL.Query().Get("seed"))) })
	mux.HandleFunc("GET /bench/path/{id}", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.PathValue("id"))) })
	mux.HandleFunc("GET /bench/cached/plaintext", func(w http.ResponseWriter, r *http.Request) { w.Write(cachedPlaintext) })
	mux.HandleFunc("GET /bench/cached/query", func(w http.ResponseWriter, r *http.Request) { value, ok := cachedQueries[r.URL.Query().Get("key")]; if !ok { http.NotFound(w, r); return }; w.Write(value) })
	http.ListenAndServe(":3000", mux)
}
