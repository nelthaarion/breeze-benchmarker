package main
import("io";"net/http";"github.com/gorilla/mux")
var cachedPlaintext=[]byte("Hello, World!")
var cachedQueries=map[string][]byte{"abcdefgh":[]byte("abcdefgh"),"ijklmnop":[]byte("ijklmnop"),"qrstuvwx":[]byte("qrstuvwx")}

func main(){r:=mux.NewRouter()
r.HandleFunc("/",func(w http.ResponseWriter,r *http.Request){w.Write([]byte(""))}).Methods("GET")
r.HandleFunc("/user/{id}",func(w http.ResponseWriter,r *http.Request){w.Write([]byte(mux.Vars(r)["id"]))}).Methods("GET")
r.HandleFunc("/user",func(w http.ResponseWriter,r *http.Request){w.Write([]byte(""))}).Methods("POST")
r.HandleFunc("/bench/plaintext",func(w http.ResponseWriter,r *http.Request){w.Write([]byte("Hello, World!"))}).Methods("GET")
r.HandleFunc("/bench/json",func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","application/json");io.Copy(w,r.Body)}).Methods("POST")
r.HandleFunc("/bench/query",func(w http.ResponseWriter,r *http.Request){io.WriteString(w,r.URL.Query().Get("seed"))}).Methods("GET")
r.HandleFunc("/bench/path/{id}",func(w http.ResponseWriter,r *http.Request){io.WriteString(w,mux.Vars(r)["id"])}).Methods("GET")
r.HandleFunc("/bench/cached/plaintext",func(w http.ResponseWriter,r *http.Request){w.Write(cachedPlaintext)}).Methods("GET")
r.HandleFunc("/bench/cached/query",func(w http.ResponseWriter,r *http.Request){v,ok:=cachedQueries[r.URL.Query().Get("key")];if !ok{http.NotFound(w,r);return};w.Write(v)}).Methods("GET")
http.ListenAndServe(":3000",r)}