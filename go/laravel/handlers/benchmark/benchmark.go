package benchmark

import (
 "net/http"
 "net/url"
 "go.laravel.com/web"
)

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func Plaintext(*web.Request)*web.Response{return web.Text(string(cachedPlaintext))}
func JSON(r *web.Request)*web.Response{
 var payload any
 if err:=r.JSONInto(&payload);err!=nil{return web.Abort(http.StatusBadRequest)}
 return web.JSON(payload)
}
func Query(r *web.Request)*web.Response{
 values,err:=url.ParseQuery(r.URL.RawQuery)
 if err!=nil{return web.Abort(http.StatusBadRequest)}
 seeds:=values["seed"]
 if len(values)!=1||len(seeds)!=1{return web.Abort(http.StatusBadRequest)}
 return web.Text(seeds[0])
}
func PathParam(r *web.Request)*web.Response{return web.Text(r.PathValue("id"))}
func CachedPlaintext(*web.Request)*web.Response{return web.Text(string(cachedPlaintext))}
func CachedQuery(r *web.Request)*web.Response{
 values,err:=url.ParseQuery(r.URL.RawQuery)
 if err!=nil{return web.Abort(http.StatusBadRequest)}
 keys:=values["key"]
 if len(values)!=1||len(keys)!=1{return web.Abort(http.StatusBadRequest)}
 value,ok:=cachedQueries[keys[0]]
 if !ok{return web.Abort(http.StatusNotFound)}
 return web.Text(string(value))
}
