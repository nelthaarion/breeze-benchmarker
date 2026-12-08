package main
import("io";"net/http";"gopkg.in/macaron.v1")
var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func main(){m:=macaron.Classic()
m.Get("/",func()string{return ""})
m.Get("/user/:name",func(c *macaron.Context)string{return c.Params("name")})
m.Post("/user",func()string{return ""})
m.Get("/bench/plaintext",func()string{return "Hello, World!"})
m.Post("/bench/json",func(c *macaron.Context)string{c.Resp.Header().Set("Content-Type","application/json");b,_:=io.ReadAll(c.Req.Body);return string(b)})
m.Get("/bench/query",func(c *macaron.Context)string{return c.Req.URL.Query().Get("seed")})
m.Get("/bench/path/:id",func(c *macaron.Context)string{return c.Params("id")})
m.Get("/bench/cached/plaintext",func()[]byte{return cachedPlaintext})
m.Get("/bench/cached/query",func(c *macaron.Context)string{v,ok:=cachedQueries[c.Req.URL.Query().Get("key")];if !ok{c.Resp.WriteHeader(404);return ""};return string(v)})
http.ListenAndServe(":3000",m)}