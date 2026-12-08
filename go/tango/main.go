package main

import (
 "io"
 "net/http"
 "gitea.com/lunny/tango"
)

type Params struct{tango.Params}
func(req *Params)Get()string{return req.Params.Get(":id")}
type BenchPath struct{tango.Params}
func(req *BenchPath)Get()string{return req.Params.Get(":id")}

type Empty struct{}
func(Empty)Get()string{return ""}
func(Empty)Post()string{return ""}

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func main(){
 t:=tango.New(tango.Logging(),tango.Recovery(false),tango.Return(),tango.Param())
 t.Get("/",new(Empty))
 t.Get("/user/:id",new(Params))
 t.Post("/user",new(Empty))
 t.Get("/bench/plaintext",func(w http.ResponseWriter,r *http.Request){_,_=w.Write(cachedPlaintext)})
 t.Post("/bench/json",func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","application/json");_,_=io.Copy(w,r.Body)})
 t.Get("/bench/query",func(w http.ResponseWriter,r *http.Request){_,_=w.Write([]byte(r.URL.Query().Get("seed")))})
 t.Get("/bench/path/:id",new(BenchPath))
 t.Get("/bench/cached/plaintext",func(w http.ResponseWriter,r *http.Request){_,_=w.Write(cachedPlaintext)})
 t.Get("/bench/cached/query",func(w http.ResponseWriter,r *http.Request){
  value,ok:=cachedQueries[r.URL.Query().Get("key")]
  if !ok{http.NotFound(w,r);return}
  _,_=w.Write(value)
 })
 t.Run()
}
