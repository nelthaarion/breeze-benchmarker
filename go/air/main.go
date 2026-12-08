package main

import (
 "bytes"
 "io"
 "github.com/aofei/air"
)

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func main(){
 a:=air.Default
 a.Address=":3000"
 a.GET("/",func(req *air.Request,res *air.Response)error{return res.WriteString("")})
 a.GET("/user/:id",func(req *air.Request,res *air.Response)error{return res.WriteString(req.Param("id").Value().String())})
 a.POST("/user",func(req *air.Request,res *air.Response)error{return res.WriteString("")})
 a.GET("/bench/plaintext",func(req *air.Request,res *air.Response)error{return res.Write(bytes.NewReader(cachedPlaintext))})
 a.POST("/bench/json",func(req *air.Request,res *air.Response)error{
  body,err:=io.ReadAll(req.Internal().Body);if err!=nil{return err}
  res.SetHeader("Content-Type","application/json")
  return res.Write(bytes.NewReader(body))
 })
 a.GET("/bench/query",func(req *air.Request,res *air.Response)error{return res.WriteString(req.Param("seed").Value().String())})
 a.GET("/bench/path/:id",func(req *air.Request,res *air.Response)error{return res.WriteString(req.Param("id").Value().String())})
 a.GET("/bench/cached/plaintext",func(req *air.Request,res *air.Response)error{return res.Write(bytes.NewReader(cachedPlaintext))})
 a.GET("/bench/cached/query",func(req *air.Request,res *air.Response)error{
  param:=req.Param("key")
  if param==nil{res.Status=404;return res.WriteString("")}
  value,ok:=cachedQueries[param.Value().String()]
  if !ok{res.Status=404;return res.WriteString("")}
  return res.Write(bytes.NewReader(value))
 })
 a.Serve()
}
