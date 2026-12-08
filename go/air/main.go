package main

import (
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
 a.GET("/bench/plaintext",func(req *air.Request,res *air.Response)error{return res.Write(cachedPlaintext)})
 a.POST("/bench/json",func(req *air.Request,res *air.Response)error{res.Header().Set("Content-Type","application/json");_,err:=io.Copy(res,req.Body);return err})
 a.GET("/bench/query",func(req *air.Request,res *air.Response)error{return res.WriteString(req.Query("seed").Value().String())})
 a.GET("/bench/path/:id",func(req *air.Request,res *air.Response)error{return res.WriteString(req.Param("id").Value().String())})
 a.GET("/bench/cached/plaintext",func(req *air.Request,res *air.Response)error{return res.Write(cachedPlaintext)})
 a.GET("/bench/cached/query",func(req *air.Request,res *air.Response)error{v,ok:=cachedQueries[req.Query("key").Value().String()];if !ok{res.WriteHeader(404);return nil};return res.Write(v)})
 a.Serve()
}
