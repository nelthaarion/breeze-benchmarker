package main

import (
 "io"
 "github.com/aerogo/aero"
)

var cachedPlaintext="Hello, World!"
var cachedQueries=map[string]string{"abcdefgh":"abcdefgh","ijklmnop":"ijklmnop","qrstuvwx":"qrstuvwx"}

func main(){
 app:=aero.New()
 app.Config.Ports.HTTP=3000
 app.Get("/",func(ctx aero.Context)error{return ctx.String("")})
 app.Get("/user/:id",func(ctx aero.Context)error{return ctx.String(ctx.Get("id"))})
 app.Post("/user",func(ctx aero.Context)error{return ctx.String("")})
 app.Get("/bench/plaintext",func(ctx aero.Context)error{return ctx.Text(cachedPlaintext)})
 app.Post("/bench/json",func(ctx aero.Context)error{
  body,err:=io.ReadAll(ctx.Request().Body())
  if err!=nil{return ctx.Error(400,"invalid body")}
  ctx.Response().SetHeader("Content-Type","application/json")
  return ctx.Bytes(body)
 })
 app.Get("/bench/query",func(ctx aero.Context)error{return ctx.Text(ctx.Query("seed"))})
 app.Get("/bench/path/:id",func(ctx aero.Context)error{return ctx.Text(ctx.Get("id"))})
 app.Get("/bench/cached/plaintext",func(ctx aero.Context)error{return ctx.Text(cachedPlaintext)})
 app.Get("/bench/cached/query",func(ctx aero.Context)error{
  value,ok:=cachedQueries[ctx.Query("key")]
  if !ok{ctx.SetStatus(404);return ctx.Text("")}
  return ctx.Text(value)
 })
 app.Run()
}
