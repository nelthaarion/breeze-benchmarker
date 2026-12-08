package main

import "github.com/AminMal/stgin"

var cachedPlaintext = "Hello, World!"
var cachedQueries = map[string]string{"abcdefgh":"abcdefgh","ijklmnop":"ijklmnop","qrstuvwx":"qrstuvwx"}

func root(stgin.RequestContext) stgin.Status { return stgin.Ok(stgin.Empty()) }
func getUser(request stgin.RequestContext) stgin.Status { return stgin.Ok(stgin.Text(request.PathParams.MustGet("name"))) }
func newUser(stgin.RequestContext) stgin.Status { return stgin.Ok(stgin.Empty()) }
func jsonEcho(request stgin.RequestContext) stgin.Status {
 var payload any
 if err:=request.Body().SafeJSONInto(&payload); err!=nil { return stgin.BadRequest(stgin.Text("invalid JSON")) }
 return stgin.Ok(stgin.Json(payload))
}
func query(request stgin.RequestContext) stgin.Status { return stgin.Ok(stgin.Text(request.QueryParams.MustGet("seed"))) }
func pathParam(request stgin.RequestContext) stgin.Status { return stgin.Ok(stgin.Text(request.PathParams.MustGet("id"))) }
func cachedQuery(request stgin.RequestContext) stgin.Status {
 value,ok:=cachedQueries[request.QueryParams.MustGet("key")]
 if !ok { return stgin.NotFound(stgin.Empty()) }
 return stgin.Ok(stgin.Text(value))
}

func main() {
 server:=stgin.NewServer(":3000")
 server.AddRoutes(
  stgin.GET("/",root),
  stgin.GET("/user/$name",getUser),
  stgin.POST("/user",newUser),
  stgin.GET("/bench/plaintext",func(stgin.RequestContext)stgin.Status{return stgin.Ok(stgin.Text(cachedPlaintext))}),
  stgin.POST("/bench/json",jsonEcho),
  stgin.GET("/bench/query?seed",query),
  stgin.GET("/bench/path/$id",pathParam),
  stgin.GET("/bench/cached/plaintext",func(stgin.RequestContext)stgin.Status{return stgin.Ok(stgin.Text(cachedPlaintext))}),
  stgin.GET("/bench/cached/query?key",cachedQuery),
 )
 server.Start()
}
