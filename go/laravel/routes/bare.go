package routes

import (
 "go.laravel.com/config"
 "go.laravel.com/routing"
 "go.laravel.com/web"

 "app/handlers/benchmark"
 "app/handlers/deserialization"
 "app/handlers/serialization"
 "app/handlers/upload"
 "app/handlers/user"
 "app/handlers/welcome"
)

func Bare(route *routing.Router,cfg *config.Config){
 route.Get("/",welcome.Show)
 route.Get("/user/{id}",user.Show)
 route.Post("/user",user.Store)
 route.Get("/serialization",serialization.Show)
 route.Post("/deserialization",deserialization.Store).Middleware(deserialization.RequireJSON).Limits(web.Limits{Fields:2000})
 route.Post("/upload",upload.Store).Middleware(upload.RequireMultipart)
 route.Get("/bench/plaintext",benchmark.Plaintext)
 route.Post("/bench/json",benchmark.JSON)
 route.Get("/bench/query",benchmark.Query)
 route.Get("/bench/path/{id}",benchmark.PathParam)
 route.Get("/bench/cached/plaintext",benchmark.CachedPlaintext)
 route.Get("/bench/cached/query",benchmark.CachedQuery)
}
