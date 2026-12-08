package main

import (
 "encoding/json"
 "log"
 "runtime"

 gogo "github.com/Snocko-main/gogo"
)

var cachedPlaintext="Hello, World!"
var cachedQueries=map[string]string{"abcdefgh":"abcdefgh","ijklmnop":"ijklmnop","qrstuvwx":"qrstuvwx"}

func main(){
 runtime.LockOSThread()
 defer runtime.UnlockOSThread()
 app,err:=gogo.NewApp()
 if err!=nil{log.Fatal(err)}
 defer app.Close()

 app.Get("/",gogo.Reply{Status:200})
 app.Get("/user/:id",func(res *gogo.Response,req *gogo.Request){res.Send(200,"text/plain; charset=utf-8",req.Param("id"))})
 app.Post("/user",func(res *gogo.Response,req *gogo.Request){res.Send(200,"text/plain; charset=utf-8","")})

 app.Get("/bench/plaintext",func(res *gogo.Response,req *gogo.Request){res.Send(200,"text/plain; charset=utf-8",cachedPlaintext)})
 app.PostAsync("/bench/json",1<<20,func(res *gogo.Response,req *gogo.Request,body []byte){
  var payload any
  if err:=json.Unmarshal(body,&payload);err!=nil{res.Send(400,"text/plain; charset=utf-8","invalid JSON");return}
  res.JSON(200,payload)
 })
 app.Get("/bench/query",func(res *gogo.Response,req *gogo.Request){res.Send(200,"text/plain; charset=utf-8",req.QueryParam("seed"))})
 app.Get("/bench/path/:id",func(res *gogo.Response,req *gogo.Request){res.Send(200,"text/plain; charset=utf-8",req.Param("id"))})
 app.Get("/bench/cached/plaintext",func(res *gogo.Response,req *gogo.Request){res.Send(200,"text/plain; charset=utf-8",cachedPlaintext)})
 app.Get("/bench/cached/query",func(res *gogo.Response,req *gogo.Request){
  value,ok:=cachedQueries[req.QueryParam("key")]
  if !ok{res.Send(404,"text/plain; charset=utf-8","");return}
  res.Send(200,"text/plain; charset=utf-8",value)
 })

 if !app.Listen(3000){log.Fatal("failed to listen on :3000")}
 app.Run()
}
