package main

import (
 "io"
 "log"
 "github.com/gogearbox/gearbox"
)

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func main() {
 app:=gearbox.New(&gearbox.Settings{Prefork:false,DisableStartupMessage:true})
 app.Get("/",func(c gearbox.Context){})
 app.Get("/user/:id",func(c gearbox.Context){c.SendString(c.Param("id"))})
 app.Post("/user",func(c gearbox.Context){})
 app.Get("/bench/plaintext",func(c gearbox.Context){c.Send(cachedPlaintext)})
 app.Post("/bench/json",func(c gearbox.Context){c.SetHeader("Content-Type","application/json"); body,_:=io.ReadAll(c.Request().Body); c.Send(body)})
 app.Get("/bench/query",func(c gearbox.Context){c.SendString(c.Query("seed"))})
 app.Get("/bench/path/:id",func(c gearbox.Context){c.SendString(c.Param("id"))})
 app.Get("/bench/cached/plaintext",func(c gearbox.Context){c.Send(cachedPlaintext)})
 app.Get("/bench/cached/query",func(c gearbox.Context){v,ok:=cachedQueries[c.Query("key")]; if !ok {c.SetStatusCode(404);return};c.Send(v)})
 log.Fatal(app.Start(":3000"))
}
