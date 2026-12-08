package routes

import (
 "github.com/goravel/framework/facades"
 "goravel/app/http/controllers"
)

func Api(){
 c:=controllers.NewApiController()
 facades.Route().Get("/",c.Index)
 facades.Route().Get("/user/{id}",c.ShowUser)
 facades.Route().Post("/user",c.CreateUser)
 facades.Route().Get("/bench/plaintext",c.Plaintext)
 facades.Route().Post("/bench/json",c.JSON)
 facades.Route().Get("/bench/query",c.Query)
 facades.Route().Get("/bench/path/{id}",c.PathParam)
 facades.Route().Get("/bench/cached/plaintext",c.CachedPlaintext)
 facades.Route().Get("/bench/cached/query",c.CachedQuery)
}
