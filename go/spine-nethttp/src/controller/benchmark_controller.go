package controller

import (
 "encoding/json"
 "net/http"

 "github.com/NARUBROWN/spine/pkg/api"
 "github.com/NARUBROWN/spine/pkg/httpx"
 "github.com/NARUBROWN/spine/pkg/input"
)

type BenchmarkController struct{}
func (*BenchmarkController) Constructor()*BenchmarkController{return &BenchmarkController{}}

type queryInput struct{Seed string `query:"seed"`}
type cachedQueryInput struct{Key string `query:"key"`}
type jsonPayload struct{Items []json.RawMessage `json:"items"`}

var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string]string{"abcdefgh":"abcdefgh","ijklmnop":"ijklmnop","qrstuvwx":"qrstuvwx"}

func textResponse(value string)httpx.Response[string]{
 return httpx.Response[string]{Body:value,Options:httpx.ResponseOptions{Headers:map[string]string{"Content-Type":"text/plain; charset=utf-8"}}}
}
func (*BenchmarkController) RegisterRoutes(r *api.Registry){
 r.GET("/",func()httpx.Response[string]{return textResponse("")})
 r.GET("/user/:id",func(id input.Path[string])httpx.Response[string]{return textResponse(*id)})
 r.POST("/user",func()httpx.Response[string]{return textResponse("")})
 r.GET("/bench/plaintext",func()httpx.Response[[]byte]{return httpx.Response[[]byte]{Body:cachedPlaintext,Options:httpx.ResponseOptions{Headers:map[string]string{"Content-Type":"text/plain; charset=utf-8"}}}})
 r.POST("/bench/json",func(body input.Body[jsonPayload])httpx.Response[json.RawMessage]{
  encoded,err:=json.Marshal(*body);if err!=nil{return httpx.Response[json.RawMessage]{Options:httpx.ResponseOptions{Status:http.StatusBadRequest}}}
  return httpx.Response[json.RawMessage]{Body:json.RawMessage(encoded),Options:httpx.ResponseOptions{Headers:map[string]string{"Content-Type":"application/json"}}}
 })
 r.GET("/bench/query",func(q input.Query[queryInput])httpx.Response[string]{return textResponse(q.Seed)})
 r.GET("/bench/path/:id",func(id input.Path[string])httpx.Response[string]{return textResponse(*id)})
 r.GET("/bench/cached/plaintext",func()httpx.Response[[]byte]{return httpx.Response[[]byte]{Body:cachedPlaintext,Options:httpx.ResponseOptions{Headers:map[string]string{"Content-Type":"text/plain; charset=utf-8"}}}})
 r.GET("/bench/cached/query",func(q input.Query[cachedQueryInput])httpx.Response[string]{v,ok:=cachedQueries[q.Key];if !ok{return httpx.Response[string]{Options:httpx.ResponseOptions{Status:http.StatusNotFound}}};return textResponse(v)})
}
