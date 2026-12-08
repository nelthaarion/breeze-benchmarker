package main
import("io";"net/http";"github.com/alexedwards/flow")
var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func main(){m:=flow.New()
m.HandleFunc("/",func(w http.ResponseWriter,r *http.Request){w.Write([]byte(""))},http.MethodGet)
m.HandleFunc("/user/:id",func(w http.ResponseWriter,r *http.Request){w.Write([]byte(r.PathValue("id")))},http.MethodGet)
m.HandleFunc("/user",func(w http.ResponseWriter,r *http.Request){w.Write([]byte(""))},http.MethodPost)
m.HandleFunc("/bench/plaintext",func(w http.ResponseWriter,r *http.Request){w.Write([]byte("Hello, World!"))},http.MethodGet)
m.HandleFunc("/bench/json",func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","application/json");io.Copy(w,r.Body)},http.MethodPost)
m.HandleFunc("/bench/query",func(w http.ResponseWriter,r *http.Request){io.WriteString(w,r.URL.Query().Get("seed"))},http.MethodGet)
m.HandleFunc("/bench/path/:id",func(w http.ResponseWriter,r *http.Request){io.WriteString(w,r.PathValue("id"))},http.MethodGet)
m.HandleFunc("/bench/cached/plaintext",func(w http.ResponseWriter,r *http.Request){w.Write(cachedPlaintext)},http.MethodGet)
m.HandleFunc("/bench/cached/query",func(w http.ResponseWriter,r *http.Request){v,ok:=cachedQueries[r.URL.Query().Get("key")];if !ok{http.NotFound(w,r);return};w.Write(v)},http.MethodGet)
http.ListenAndServe(":3000",m)}