package main

import "github.com/aerogo/aero"

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func main(){
 app:=aero.New()
 app.Config.Ports.HTTP=3000
 app.Get("/",func(ctx aero.Context)error{return ctx.String("")})
 app.Get("/user/:id",func(ctx aero.Context)error{return ctx.String(ctx.Get("id"))})
 app.Post("/user",func(ctx aero.Context)error{return ctx.String("")})
 app.Get("/bench/plaintext",func(ctx aero.Context)error{return ctx.Bytes(cachedPlaintext)})
 app.Post("/bench/json",func(ctx aero.Context)error{ctx.Response().Header().Set("Content-Type","application/json");return ctx.Bytes(ctx.Request().Body())})
 app.Get("/bench/query",func(ctx aero.Context)error{return ctx.String(ctx.Query("seed"))})
 app.Get("/bench/path/:id",func(ctx aero.Context)error{return ctx.String(ctx.Get("id"))})
 app.Get("/bench/cached/plaintext",func(ctx aero.Context)error{return ctx.Bytes(cachedPlaintext)})
 app.Get("/bench/cached/query",func(ctx aero.Context)error{v,ok:=cachedQueries[ctx.Query("key")];if !ok{return ctx.Status(404)};return ctx.Bytes(v)})
 app.Run()
}
