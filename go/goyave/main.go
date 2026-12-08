package main

import (
 "fmt"
 "io"
 "net/http"
 "os"

 "goyave.dev/goyave/v5"
 "goyave.dev/goyave/v5/util/errors"
)

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func empty(r *goyave.Response,_ *goyave.Request){r.Status(http.StatusOK)}
func jsonEcho(r *goyave.Response,req *goyave.Request){body,err:=io.ReadAll(req.Body());if err!=nil{r.Status(http.StatusBadRequest);return};r.Header().Set("Content-Type","application/json");r.Status(http.StatusOK);_,_=r.Write(body)}
func query(r *goyave.Response,req *goyave.Request){r.String(http.StatusOK,req.URL().Query().Get("seed"))}
func cachedQuery(r *goyave.Response,req *goyave.Request){v,ok:=cachedQueries[req.URL().Query().Get("key")];if !ok{r.Status(http.StatusNotFound);return};_,_=r.Write(v)}
func registerRoutes(_ *goyave.Server,router *goyave.Router){
 router.Get("/",empty)
 router.Get("/user/{id}",func(r *goyave.Response,req *goyave.Request){r.String(http.StatusOK,req.RouteParams["id"])})
 router.Post("/user",empty)
 router.Get("/bench/plaintext",func(r *goyave.Response,_ *goyave.Request){_,_=r.Write(cachedPlaintext)})
 router.Post("/bench/json",jsonEcho)
 router.Get("/bench/query",query)
 router.Get("/bench/path/{id}",func(r *goyave.Response,req *goyave.Request){r.String(http.StatusOK,req.RouteParams["id"])})
 router.Get("/bench/cached/plaintext",func(r *goyave.Response,_ *goyave.Request){_,_=r.Write(cachedPlaintext)})
 router.Get("/bench/cached/query",cachedQuery)
}
func main(){
 server,err:=goyave.New(goyave.Options{})
 if err!=nil{fmt.Fprintln(os.Stderr,err.(*errors.Error).String());os.Exit(1)}
 server.RegisterSignalHook()
 server.RegisterRoutes(registerRoutes)
 if err:=server.Start();err!=nil{server.Logger.Error(err);os.Exit(2)}
}
