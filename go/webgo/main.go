package main

import (
 "io"
 "net/http"
 "time"
 "github.com/naughtygopher/webgo/v7"
)

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func empty(w http.ResponseWriter,r *http.Request){}
func userID(w http.ResponseWriter,r *http.Request){_,_=w.Write([]byte(webgo.Context(r).URIParams["id"]))}
func jsonEcho(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","application/json");_,_=io.Copy(w,r.Body)}
func query(w http.ResponseWriter,r *http.Request){_,_=w.Write([]byte(r.URL.Query().Get("seed")))}
func cachedQuery(w http.ResponseWriter,r *http.Request){v,ok:=cachedQueries[r.URL.Query().Get("key")];if !ok{http.NotFound(w,r);return};_,_=w.Write(v)}
func getRoutes()[]*webgo.Route{return []*webgo.Route{
{Name:"root",Method:http.MethodGet,Pattern:"/",Handlers:[]http.HandlerFunc{empty},TrailingSlash:true},
{Name:"user",Method:http.MethodGet,Pattern:"/user/:id",Handlers:[]http.HandlerFunc{userID},TrailingSlash:true},
{Name:"user-post",Method:http.MethodPost,Pattern:"/user",Handlers:[]http.HandlerFunc{empty},TrailingSlash:true},
{Name:"plain",Method:http.MethodGet,Pattern:"/bench/plaintext",Handlers:[]http.HandlerFunc{func(w http.ResponseWriter,r *http.Request){_,_=w.Write(cachedPlaintext)}},TrailingSlash:true},
{Name:"json",Method:http.MethodPost,Pattern:"/bench/json",Handlers:[]http.HandlerFunc{jsonEcho},TrailingSlash:true},
{Name:"query",Method:http.MethodGet,Pattern:"/bench/query",Handlers:[]http.HandlerFunc{query},TrailingSlash:true},
{Name:"path",Method:http.MethodGet,Pattern:"/bench/path/:id",Handlers:[]http.HandlerFunc{userID},TrailingSlash:true},
{Name:"cached-plain",Method:http.MethodGet,Pattern:"/bench/cached/plaintext",Handlers:[]http.HandlerFunc{func(w http.ResponseWriter,r *http.Request){_,_=w.Write(cachedPlaintext)}},TrailingSlash:true},
{Name:"cached-query",Method:http.MethodGet,Pattern:"/bench/cached/query",Handlers:[]http.HandlerFunc{cachedQuery},TrailingSlash:true},
}}
func main(){cfg:=&webgo.Config{Host:"",Port:"3000",ReadTimeout:10*time.Second,WriteTimeout:10*time.Second};webgo.NewRouter(cfg,getRoutes()...).Start()}
