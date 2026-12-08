package main

import (
 "log"
 "github.com/gogearbox/gearbox"
)

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func main(){
 app:=gearbox.New(&gearbox.Settings{Prefork:false,DisableStartupMessage:true})
 app.Get("/",func(c gearbox.Context){})
 app.Get("/user/:id",func(c gearbox.Context){c.SendString(c.Param("id"))})
 app.Post("/user",func(c gearbox.Context){})
 app.Get("/bench/plaintext",func(c gearbox.Context){c.SendBytes(cachedPlaintext)})
 app.Post("/bench/json",func(c gearbox.Context){c.Context().Response.Header.SetContentType("application/json");c.SendString(c.Body())})
 app.Get("/bench/query",func(c gearbox.Context){c.SendString(c.Query("seed"))})
 app.Get("/bench/path/:id",func(c gearbox.Context){c.SendString(c.Param("id"))})
 app.Get("/bench/cached/plaintext",func(c gearbox.Context){c.SendBytes(cachedPlaintext)})
 app.Get("/bench/cached/query",func(c gearbox.Context){
  value,ok:=cachedQueries[c.Query("key")]
  if !ok{c.Status(404).SendString("");return}
  c.SendBytes(value)
 })
 log.Fatal(app.Start(":3000"))
}
