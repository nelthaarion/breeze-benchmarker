//go:generate go run github.com/roblillack/mars/cmd/mars-gen register-controllers .

package main

import (
 "encoding/json"
 "io"
 "github.com/roblillack/mars"
)

type App struct{*mars.Controller}
var cachedPlaintext="Hello, World!"
var cachedQueries=map[string]string{"abcdefgh":"abcdefgh","ijklmnop":"ijklmnop","qrstuvwx":"qrstuvwx"}

func(a App)Index()mars.Result{return a.RenderText("")}
func(a App)GetUser(id string)mars.Result{return a.RenderText(id)}
func(a App)PostUser()mars.Result{return a.RenderText("")}
func(a App)BenchPlaintext()mars.Result{return a.RenderText(cachedPlaintext)}
func(a App)BenchJSON()mars.Result{body,err:=io.ReadAll(a.Request.Body);if err!=nil{return a.RenderError(err)};return a.RenderJSON(json.RawMessage(body))}
func(a App)BenchQuery()mars.Result{return a.RenderText(a.Request.URL.Query().Get("seed"))}
func(a App)BenchPath(id string)mars.Result{return a.RenderText(id)}
func(a App)BenchCachedPlaintext()mars.Result{return a.RenderText(cachedPlaintext)}
func(a App)BenchCachedQuery()mars.Result{v,ok:=cachedQueries[a.Request.URL.Query().Get("key")];if !ok{a.Response.Status=404;return a.RenderText("")};return a.RenderText(v)}

func main(){
 RegisterControllers()
 mars.HttpAddr=":3000"
 mars.RoutesFile="routes.conf"
 mars.DisableCSRF=true
 mars.SetupRouter()
 mars.Run()
}
