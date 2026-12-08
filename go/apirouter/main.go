package main
import("io";"net/http";"github.com/cnotch/apirouter")
var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func main(){r:=apirouter.New(
apirouter.API("GET","/",func(w http.ResponseWriter,r *http.Request,p apirouter.Params){io.WriteString(w,"")}),
apirouter.API("GET","/user/:id",func(w http.ResponseWriter,r *http.Request,p apirouter.Params){io.WriteString(w,p.ByName("id"))}),
apirouter.API("POST","/user",func(w http.ResponseWriter,r *http.Request,p apirouter.Params){io.WriteString(w,"")}),
apirouter.API("GET","/bench/plaintext",func(w http.ResponseWriter,r *http.Request,p apirouter.Params){w.Write([]byte("Hello, World!"))}),
apirouter.API("POST","/bench/json",func(w http.ResponseWriter,r *http.Request,p apirouter.Params){w.Header().Set("Content-Type","application/json");io.Copy(w,r.Body)}),
apirouter.API("GET","/bench/query",func(w http.ResponseWriter,r *http.Request,p apirouter.Params){io.WriteString(w,r.URL.Query().Get("seed"))}),
apirouter.API("GET","/bench/path/:id",func(w http.ResponseWriter,r *http.Request,p apirouter.Params){io.WriteString(w,p.ByName("id"))}),
apirouter.API("GET","/bench/cached/plaintext",func(w http.ResponseWriter,r *http.Request,p apirouter.Params){w.Write(cachedPlaintext)}),
apirouter.API("GET","/bench/cached/query",func(w http.ResponseWriter,r *http.Request,p apirouter.Params){v,ok:=cachedQueries[r.URL.Query().Get("key")];if !ok{http.NotFound(w,r);return};w.Write(v)}));http.ListenAndServe(":3000",r)}