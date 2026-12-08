package main

import (
 "io"
 "net/http"
 "gitee.com/aurora-engine/aurora"
)

type Server struct{*aurora.Engine}
var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func (server *Server) ServerInit(){}
func (server *Server) Router(){
 server.Get("/",func()string{return ""})
 server.Get("/user/{id}",func(id string)string{return id})
 server.Post("/user",func()string{return ""})
 server.Get("/bench/plaintext",func(w http.ResponseWriter){_,_=w.Write(cachedPlaintext)})
 server.Post("/bench/json",func(w http.ResponseWriter,req *http.Request){w.Header().Set("Content-Type","application/json");_,_=io.Copy(w,req.Body)})
 server.Get("/bench/query",func(w http.ResponseWriter,req *http.Request){_,_=w.Write([]byte(req.URL.Query().Get("seed")))})
 server.Get("/bench/path/{id}",func(id string)string{return id})
 server.Get("/bench/cached/plaintext",func(w http.ResponseWriter){_,_=w.Write(cachedPlaintext)})
 server.Get("/bench/cached/query",func(w http.ResponseWriter,req *http.Request){v,ok:=cachedQueries[req.URL.Query().Get("key")];if !ok{w.WriteHeader(404);return};_,_=w.Write(v)})
}
