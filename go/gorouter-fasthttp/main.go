package main

import (
 "log"

 "github.com/valyala/fasthttp"
 "github.com/vardius/gorouter/v5/fastrouter"
)

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func empty(ctx *fasthttp.RequestCtx) {}
func jsonEcho(ctx *fasthttp.RequestCtx) { ctx.Response.Header.SetContentType("application/json"); ctx.Response.SetBody(ctx.PostBody()) }
func query(ctx *fasthttp.RequestCtx) { ctx.SetBody(ctx.QueryArgs().Peek("seed")) }
func pathParam(ctx *fasthttp.RequestCtx) { ctx.SetBodyString(fastrouter.Param(ctx,"id")) }
func cachedQuery(ctx *fasthttp.RequestCtx) {
 value,ok:=cachedQueries[string(ctx.QueryArgs().Peek("key"))]
 if !ok { ctx.SetStatusCode(fasthttp.StatusNotFound); return }
 ctx.SetBody(value)
}

func main() {
 r:=fastrouter.New()
 r.GET("/",empty)
 r.GET("/user/{id}",pathParam)
 r.POST("/user",empty)
 r.GET("/bench/plaintext",func(c *fasthttp.RequestCtx){c.SetBody(cachedPlaintext)})
 r.POST("/bench/json",jsonEcho)
 r.GET("/bench/query",query)
 r.GET("/bench/path/{id}",pathParam)
 r.GET("/bench/cached/plaintext",func(c *fasthttp.RequestCtx){c.SetBody(cachedPlaintext)})
 r.GET("/bench/cached/query",cachedQuery)
 log.Fatal(fasthttp.ListenAndServe(":3000",r.HandleFastHTTP))
}
