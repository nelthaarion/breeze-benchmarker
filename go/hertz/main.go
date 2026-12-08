package main

import (
 "context"
 "github.com/cloudwego/hertz/pkg/app"
 "github.com/cloudwego/hertz/pkg/app/server"
)

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}
func main(){
 r:=server.New(server.WithHostPorts(":3000"),server.WithDisableHeaderNamesNormalizing(true),server.WithDisablePrintRoute(true))
 r.GET("/",func(_ context.Context,c *app.RequestContext){})
 r.GET("/user/:name",func(_ context.Context,c *app.RequestContext){c.Response.SetBodyString(c.Param("name"))})
 r.POST("/user",func(_ context.Context,c *app.RequestContext){})
 r.GET("/bench/plaintext",func(_ context.Context,c *app.RequestContext){c.Response.SetBody(cachedPlaintext)})
 r.POST("/bench/json",func(_ context.Context,c *app.RequestContext){c.Response.Header.SetContentType("application/json");c.Response.SetBody(c.Request.Body())})
 r.GET("/bench/query",func(_ context.Context,c *app.RequestContext){c.Response.SetBodyString(c.Query("seed"))})
 r.GET("/bench/path/:id",func(_ context.Context,c *app.RequestContext){c.Response.SetBodyString(c.Param("id"))})
 r.GET("/bench/cached/plaintext",func(_ context.Context,c *app.RequestContext){c.Response.SetBody(cachedPlaintext)})
 r.GET("/bench/cached/query",func(_ context.Context,c *app.RequestContext){v,ok:=cachedQueries[string(c.Query("key"))];if !ok{c.Status(404);return};c.Response.SetBody(v)})
 r.Spin()
}
