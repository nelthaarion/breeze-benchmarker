package main

import (
 "io"
 "net/http"
 "github.com/uptrace/bunrouter"
)

var cachedPlaintext = []byte("Hello, World!")
var cachedQueries = map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func main() {
 r:=bunrouter.New()
 r.GET("/",func(w http.ResponseWriter,req bunrouter.Request) error { _,_ = w.Write(nil); return nil })
 r.GET("/user/:name",func(w http.ResponseWriter,req bunrouter.Request) error { _,_ = w.Write([]byte(req.Param("name"))); return nil })
 r.POST("/user",func(w http.ResponseWriter,req bunrouter.Request) error { _,_ = w.Write(nil); return nil })
 r.GET("/bench/plaintext",func(w http.ResponseWriter,req bunrouter.Request) error { _,_ = w.Write(cachedPlaintext); return nil })
 r.POST("/bench/json",func(w http.ResponseWriter,req bunrouter.Request) error { w.Header().Set("Content-Type","application/json"); _,err:=io.Copy(w,req.Body); return err })
 r.GET("/bench/query",func(w http.ResponseWriter,req bunrouter.Request) error { _,_ = w.Write([]byte(req.URL.Query().Get("seed"))); return nil })
 r.GET("/bench/path/:id",func(w http.ResponseWriter,req bunrouter.Request) error { _,_ = w.Write([]byte(req.Param("id"))); return nil })
 r.GET("/bench/cached/plaintext",func(w http.ResponseWriter,req bunrouter.Request) error { _,_ = w.Write(cachedPlaintext); return nil })
 r.GET("/bench/cached/query",func(w http.ResponseWriter,req bunrouter.Request) error { v,ok:=cachedQueries[req.URL.Query().Get("key")]; if !ok { http.NotFound(w,req.Request); return nil }; _,_ = w.Write(v); return nil })
 _ = http.ListenAndServe(":3000",r)
}
