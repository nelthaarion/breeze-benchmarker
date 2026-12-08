package main

import (
 "log"
 "github.com/fasthttp/router"
 "github.com/valyala/fasthttp"
)

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}
func empty(ctx *fasthttp.RequestCtx) {}
func path(ctx *fasthttp.RequestCtx) { ctx.SetBodyString(ctx.UserValue("id").(string)) }
func jsonEcho(ctx *fasthttp.RequestCtx) {ctx.Response.Header.SetContentType("application/json");ctx.Response.SetBody(ctx.PostBody())}
func query(ctx *fasthttp.RequestCtx) {ctx.SetBody(ctx.QueryArgs().Peek("seed"))}
func cachedQuery(ctx *fasthttp.RequestCtx) {v,ok:=cachedQueries[string(ctx.QueryArgs().Peek("key"))];if !ok{ctx.SetStatusCode(404);return};ctx.SetBody(v)}
func main(){
 r:=router.New()
 r.GET("/",empty);r.GET("/user/{id}",path);r.POST("/user",empty)
 r.GET("/bench/plaintext",func(c *fasthttp.RequestCtx){c.SetBody(cachedPlaintext)})
 r.POST("/bench/json",jsonEcho);r.GET("/bench/query",query);r.GET("/bench/path/{id}",path)
 r.GET("/bench/cached/plaintext",func(c *fasthttp.RequestCtx){c.SetBody(cachedPlaintext)})
 r.GET("/bench/cached/query",cachedQuery)
 log.Fatal(fasthttp.ListenAndServe(":3000",r.Handler))
}
