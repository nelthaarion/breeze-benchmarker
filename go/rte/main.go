package main

import (
 "io"
 "log"
 "net/http"
 "os"
 "github.com/jwilner/rte"
)

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func empty(w http.ResponseWriter,r *http.Request){}
func jsonEcho(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","application/json");_,_=io.Copy(w,r.Body)}
func query(w http.ResponseWriter,r *http.Request){_,_=w.Write([]byte(r.URL.Query().Get("seed")))}
func path(w http.ResponseWriter,r *http.Request,id string){_,_=w.Write([]byte(id))}
func cachedQuery(w http.ResponseWriter,r *http.Request){v,ok:=cachedQueries[r.URL.Query().Get("key")];if !ok{http.NotFound(w,r);return};_,_=w.Write(v)}

func main(){
 routes:=rte.Routes(
  "GET /",empty,
  "GET /user/:id",path,
  "POST /user",empty,
  "GET /bench/plaintext",func(w http.ResponseWriter,r *http.Request){_,_=w.Write(cachedPlaintext)},
  "POST /bench/json",jsonEcho,
  "GET /bench/query",query,
  "GET /bench/path/:id",path,
  "GET /bench/cached/plaintext",func(w http.ResponseWriter,r *http.Request){_,_=w.Write(cachedPlaintext)},
  "GET /bench/cached/query",cachedQuery,
 )
 log.Fatal(http.ListenAndServe(os.Getenv("SERVER_ADDRESS"),rte.Must(routes)))
}
