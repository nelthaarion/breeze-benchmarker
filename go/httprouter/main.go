package main
import("io";"net/http";"github.com/julienschmidt/httprouter")
var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func main(){r:=httprouter.New()
r.GET("/",func(w http.ResponseWriter,q *http.Request,p httprouter.Params){w.Write([]byte(""))})
r.GET("/user/:name",func(w http.ResponseWriter,q *http.Request,p httprouter.Params){io.WriteString(w,p.ByName("name"))})
r.POST("/user",func(w http.ResponseWriter,q *http.Request,p httprouter.Params){w.Write([]byte(""))})
r.GET("/bench/plaintext",func(w http.ResponseWriter,q *http.Request,p httprouter.Params){w.Write([]byte("Hello, World!"))})
r.POST("/bench/json",func(w http.ResponseWriter,q *http.Request,p httprouter.Params){w.Header().Set("Content-Type","application/json");io.Copy(w,q.Body)})
r.GET("/bench/query",func(w http.ResponseWriter,q *http.Request,p httprouter.Params){io.WriteString(w,q.URL.Query().Get("seed"))})
r.GET("/bench/path/:id",func(w http.ResponseWriter,q *http.Request,p httprouter.Params){io.WriteString(w,p.ByName("id"))})
r.GET("/bench/cached/plaintext",func(w http.ResponseWriter,q *http.Request,p httprouter.Params){w.Write(cachedPlaintext)})
r.GET("/bench/cached/query",func(w http.ResponseWriter,q *http.Request,p httprouter.Params){v,ok:=cachedQueries[q.URL.Query().Get("key")];if !ok{http.NotFound(w,q);return};w.Write(v)})
http.ListenAndServe(":3000",r)}