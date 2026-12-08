Marten.routes.draw do
  path "/", RootHandler, name: "root"
  path "/user", UserCreateHandler, name: "user_create"
  path "/user/<id:str>", UserDetailHandler, name: "user_detail"
  path "/bench/plaintext", BenchmarkPlaintextHandler, name: "bench_plaintext"
  path "/bench/json", BenchmarkJSONHandler, name: "bench_json"
  path "/bench/query", BenchmarkQueryHandler, name: "bench_query"
  path "/bench/path/<id:str>", BenchmarkPathHandler, name: "bench_path"
  path "/bench/cached/plaintext", BenchmarkCachedPlaintextHandler, name: "bench_cached_plaintext"
  path "/bench/cached/query", BenchmarkCachedQueryHandler, name: "bench_cached_query"
end
